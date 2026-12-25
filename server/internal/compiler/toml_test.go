package compiler

import (
	"strings"
	"testing"

	"easyzt-server/internal/model"
)

func TestCompileTOMLContainsEasyTierV2Fields(t *testing.T) {
	netObj := model.Network{
		ID:              "a1b2c3d4e5000001",
		Name:            "Lab Network",
		CIDR:            "10.144.0.0/24",
		ETNetworkName:   "ezt-a1b2c3d4e5000001",
		ETNetworkSecret: "super-secret-hex-value",
		ManagedRoutes: []model.ManagedRoute{
			{Target: "192.168.50.0/24", MappedCIDR: "192.168.150.0/24", ViaNodeID: "1122334455"},
			{Target: "192.168.99.0/24", ViaNodeID: "9988776655"},
		},
		Flags: model.NetworkFlags{
			DefaultProtocol:  "quic",
			EnableEncryption: true,
			EnableIPv6:       false,
			MTU:              1400,
			LatencyFirst:     true,
			EnableKCPProxy:   true,
			EnableQUICProxy:  false,
			AcceptDNS:        true,
			PrivateMode:      true,
			DisableP2P:       false,
			MultiThread:      true,
		},
		Revision: 3,
	}
	member := model.Member{
		NetworkID:      netObj.ID,
		NodeID:         "1122334455",
		Name:           "home \"gateway\"\nnode",
		AssignedIP:     "10.144.0.5",
		ProxyCIDRs:     []string{"172.16.0.0/24"},
		EnableExitNode: true,
		Revision:       4,
	}

	out1, err := CompileTOML(CompileOptions{
		Network:  netObj,
		Member:   member,
		PeerURIs: []string{"udp://relay2:11010", "tcp://relay1:11010", "tcp://relay1:11010"},
	})
	if err != nil {
		t.Fatalf("CompileTOML failed: %v", err)
	}
	out2, err := CompileTOML(CompileOptions{
		Network:  netObj,
		Member:   member,
		PeerURIs: []string{"tcp://relay1:11010", "udp://relay2:11010"},
	})
	if err != nil {
		t.Fatalf("CompileTOML second call failed: %v", err)
	}
	if out1 != out2 {
		t.Fatalf("CompileTOML output is not deterministic:\n%s\n---\n%s", out1, out2)
	}

	checks := []string{
		`instance_name = "ezt-a1b2c3d4e5000001"`,
		`hostname = "home \"gateway\"node"`,
		`ipv4 = "10.144.0.5/24"`,
		`dhcp = false`,
		`[network_identity]`,
		`network_name = "ezt-a1b2c3d4e5000001"`,
		`network_secret = "super-secret-hex-value"`,
		`uri = "tcp://relay1:11010"`,
		`uri = "udp://relay2:11010"`,
		`cidr = "172.16.0.0/24"`,
		`cidr = "192.168.50.0/24"`,
		`mapped_cidr = "192.168.150.0/24"`,
		`default_protocol = "quic"`,
		`mtu = 1400`,
		`enable_exit_node = true`,
		`enable_kcp_proxy = true`,
		`accept_dns = true`,
		`private_mode = true`,
	}
	for _, want := range checks {
		if !strings.Contains(out1, want) {
			t.Errorf("expected TOML to contain %q, got:\n%s", want, out1)
		}
	}
	if strings.Contains(out1, "192.168.99.0/24") {
		t.Errorf("should not include route assigned to another node")
	}
}
