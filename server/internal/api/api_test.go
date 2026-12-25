package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"easyzt-server/internal/model"
	"easyzt-server/internal/store"
)

func setupTestServer(t *testing.T) (*httptest.Server, *store.Store) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open memory store: %v", err)
	}
	if err := st.Bootstrap("admin", "secret123", "Test Controller", ""); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	ts := httptest.NewServer(NewServer(st, "http://test.local:8080"))
	t.Cleanup(func() {
		ts.Close()
		_ = st.Close()
	})
	return ts, st
}

func doJSON(t *testing.T, ts *httptest.Server, method, path, token string, body any) (int, []byte) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req, err := http.NewRequest(method, ts.URL+path, &buf)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("http %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	var out bytes.Buffer
	_, _ = out.ReadFrom(resp.Body)
	return resp.StatusCode, out.Bytes()
}

func loginAdmin(t *testing.T, ts *httptest.Server) string {
	t.Helper()
	code, data := doJSON(t, ts, "POST", "/api/v1/auth/login", "", map[string]string{
		"username": "admin",
		"password": "secret123",
	})
	if code != http.StatusOK {
		t.Fatalf("expected 200 login, got %d: %s", code, string(data))
	}
	var resp struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(data, &resp); err != nil || resp.Token == "" {
		t.Fatalf("missing token in login response: %s", string(data))
	}
	return resp.Token
}

func TestFullPrivateAndPublicNetworkLifecycle(t *testing.T) {
	ts, _ := setupTestServer(t)

	// 1. Protected route rejects unauthenticated access.
	code, _ := doJSON(t, ts, "GET", "/api/v1/networks", "", nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauth /networks, got %d", code)
	}

	// 2. Admin login + add self-hosted relay.
	token := loginAdmin(t, ts)
	code, data := doJSON(t, ts, "POST", "/api/v1/relays", token, map[string]any{
		"name":       "Relay 1",
		"uri":        "tcp://relay1.local:11010",
		"region":     "cn",
		"is_default": true,
		"enabled":    true,
	})
	if code != http.StatusCreated {
		t.Fatalf("create relay failed: %d %s", code, string(data))
	}

	// 3. Create a private network.
	code, data = doJSON(t, ts, "POST", "/api/v1/networks", token, map[string]any{
		"name":    "Office Private",
		"cidr":    "10.144.10.0/24",
		"private": true,
	})
	if code != http.StatusCreated {
		t.Fatalf("create private network failed: %d %s", code, string(data))
	}
	var privNet model.Network
	_ = json.Unmarshal(data, &privNet)
	if len(privNet.ID) != 16 {
		t.Fatalf("expected 16-hex network id, got %q", privNet.ID)
	}

	// 4. Check controller profile includes default relay.
	code, data = doJSON(t, ts, "GET", "/api/v1/controller/profile", "", nil)
	if code != http.StatusOK {
		t.Fatalf("get profile failed: %d", code)
	}
	var profile model.ControllerProfile
	_ = json.Unmarshal(data, &profile)
	if len(profile.DefaultRelays) != 1 || profile.DefaultRelays[0] != "tcp://relay1.local:11010" {
		t.Fatalf("unexpected profile relays: %+v", profile)
	}

	// 5. Client syncs for private network -> pending_auth, NO TOML or secret leaked!
	nodeSecret := "0123456789abcdef0123456789abcdef"
	code, data = doJSON(t, ts, "POST", "/api/v1/client/sync", "", model.ClientSyncRequest{
		NodeID:       "abcdef1234",
		DeviceSecret: nodeSecret,
		Hostname:     "laptop-01",
		OS:           "linux",
		Arch:         "amd64",
		AppVersion:   "1.0.0",
		DesiredNetworks: []model.DesiredNetworkRequest{
			{NetworkID: privNet.ID},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("client sync failed: %d %s", code, string(data))
	}
	var syncResp model.ClientSyncResponse
	_ = json.Unmarshal(data, &syncResp)
	if len(syncResp.Networks) != 1 || syncResp.Networks[0].Status != "pending_auth" {
		t.Fatalf("expected pending_auth, got %+v", syncResp.Networks)
	}
	if syncResp.Networks[0].EasyTierTOML != "" || strings.Contains(string(data), "network_secret") {
		t.Fatalf("secret or TOML leaked before authorization: %s", string(data))
	}

	// 6. Anti-spoofing: different secret with same node_id -> 401.
	code, _ = doJSON(t, ts, "POST", "/api/v1/client/sync", "", model.ClientSyncRequest{
		NodeID:          "abcdef1234",
		DeviceSecret:    "ffffffffffffffffffffffffffffffff",
		DesiredNetworks: []model.DesiredNetworkRequest{{NetworkID: privNet.ID}},
	})
	if code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on spoofed device secret, got %d", code)
	}

	// 7. Admin authorizes member -> IPAM auto-assigns IP.
	code, data = doJSON(t, ts, "PATCH", "/api/v1/networks/"+privNet.ID+"/members/abcdef1234", token, map[string]any{
		"authorized": true,
	})
	if code != http.StatusOK {
		t.Fatalf("authorize member failed: %d %s", code, string(data))
	}
	var member model.Member
	_ = json.Unmarshal(data, &member)
	if !member.Authorized || member.AssignedIP != "10.144.10.1" {
		t.Fatalf("unexpected authorized member: %+v", member)
	}

	// 8. Client syncs -> authorized + valid TOML containing relay & assigned IP.
	code, data = doJSON(t, ts, "POST", "/api/v1/client/sync", "", model.ClientSyncRequest{
		NodeID:          "abcdef1234",
		DeviceSecret:    nodeSecret,
		DesiredNetworks: []model.DesiredNetworkRequest{{NetworkID: privNet.ID}},
	})
	var syncResp2 model.ClientSyncResponse
	_ = json.Unmarshal(data, &syncResp2)
	n0 := syncResp2.Networks[0]
	if n0.Status != "authorized" || !strings.Contains(n0.EasyTierTOML, `ipv4 = "10.144.10.1/24"`) || !strings.Contains(n0.EasyTierTOML, "tcp://relay1.local:11010") {
		t.Fatalf("unexpected authorized sync result: %+v", n0)
	}
	firstRev := n0.Revision
	firstTOML := n0.EasyTierTOML

	// 9. Admin updates IP and adds proxy CIDR -> revision increments.
	code, data = doJSON(t, ts, "PATCH", "/api/v1/networks/"+privNet.ID+"/members/abcdef1234", token, map[string]any{
		"assigned_ip": "10.144.10.42",
		"proxy_cidrs": []string{"192.168.88.0/24"},
	})
	if code != http.StatusOK {
		t.Fatalf("update member ip failed: %d %s", code, string(data))
	}
	code, data = doJSON(t, ts, "POST", "/api/v1/client/sync", "", model.ClientSyncRequest{
		NodeID:          "abcdef1234",
		DeviceSecret:    nodeSecret,
		DesiredNetworks: []model.DesiredNetworkRequest{{NetworkID: privNet.ID}},
	})
	var syncResp3 model.ClientSyncResponse
	_ = json.Unmarshal(data, &syncResp3)
	if syncResp3.Networks[0].Revision <= firstRev || !strings.Contains(syncResp3.Networks[0].EasyTierTOML, "10.144.10.42/24") || !strings.Contains(syncResp3.Networks[0].EasyTierTOML, "192.168.88.0/24") {
		t.Fatalf("expected updated IP/proxy CIDR and higher rev, got %+v", syncResp3.Networks[0])
	}
	beforeRotate := syncResp3.Networks[0].EasyTierTOML

	// 10. Rotate secret -> revision increments and secret changes.
	code, _ = doJSON(t, ts, "POST", "/api/v1/networks/"+privNet.ID+"/rotate-secret", token, nil)
	if code != http.StatusOK {
		t.Fatalf("rotate secret failed: %d", code)
	}
	code, data = doJSON(t, ts, "POST", "/api/v1/client/sync", "", model.ClientSyncRequest{
		NodeID:          "abcdef1234",
		DeviceSecret:    nodeSecret,
		DesiredNetworks: []model.DesiredNetworkRequest{{NetworkID: privNet.ID}},
	})
	var syncResp4 model.ClientSyncResponse
	_ = json.Unmarshal(data, &syncResp4)
	if syncResp4.Networks[0].EasyTierTOML == beforeRotate || syncResp4.Networks[0].EasyTierTOML == firstTOML {
		t.Fatalf("expected rotated secret to change compiled TOML")
	}

	// 11. Admin revokes -> revoked, NO TOML leaked.
	code, _ = doJSON(t, ts, "PATCH", "/api/v1/networks/"+privNet.ID+"/members/abcdef1234", token, map[string]any{
		"revoked": true,
	})
	if code != http.StatusOK {
		t.Fatalf("revoke failed: %d", code)
	}
	code, data = doJSON(t, ts, "POST", "/api/v1/client/sync", "", model.ClientSyncRequest{
		NodeID:          "abcdef1234",
		DeviceSecret:    nodeSecret,
		DesiredNetworks: []model.DesiredNetworkRequest{{NetworkID: privNet.ID}},
	})
	var syncResp5 model.ClientSyncResponse
	_ = json.Unmarshal(data, &syncResp5)
	if syncResp5.Networks[0].Status != "revoked" || syncResp5.Networks[0].EasyTierTOML != "" || strings.Contains(string(data), "network_secret") {
		t.Fatalf("expected revoked with empty TOML, got %+v", syncResp5.Networks[0])
	}

	// 12. Public network auto-authorizes on first join.
	code, data = doJSON(t, ts, "POST", "/api/v1/networks", token, map[string]any{
		"name":    "Open Mesh",
		"cidr":    "10.144.20.0/24",
		"private": false,
	})
	var pubNet model.Network
	_ = json.Unmarshal(data, &pubNet)
	code, data = doJSON(t, ts, "POST", "/api/v1/client/sync", "", model.ClientSyncRequest{
		NodeID:          "1122334455",
		DeviceSecret:    "9999999999abcdef9999999999abcdef",
		Hostname:        "phone-01",
		DesiredNetworks: []model.DesiredNetworkRequest{{NetworkID: pubNet.ID}},
	})
	var syncResp6 model.ClientSyncResponse
	_ = json.Unmarshal(data, &syncResp6)
	if syncResp6.Networks[0].Status != "authorized" || syncResp6.Networks[0].AssignedIP != "10.144.20.1" {
		t.Fatalf("expected auto-authorized public member, got %+v", syncResp6.Networks[0])
	}

	// 13. Client leave removes membership.
	code, _ = doJSON(t, ts, "POST", "/api/v1/client/leave", "", model.ClientLeaveRequest{
		NodeID:       "1122334455",
		DeviceSecret: "9999999999abcdef9999999999abcdef",
		NetworkID:    pubNet.ID,
	})
	if code != http.StatusOK {
		t.Fatalf("client leave failed: %d", code)
	}
	code, data = doJSON(t, ts, "GET", "/api/v1/networks/"+pubNet.ID+"/members", token, nil)
	if code != http.StatusOK || strings.Contains(string(data), "1122334455") {
		t.Fatalf("expected node removed after leave, got %s", string(data))
	}
}
