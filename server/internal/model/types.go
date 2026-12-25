package model

import "time"

const ServerVersion = "1.0.0"

// User represents an administrator account.
type User struct {
	ID           int64     `json:"id"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"-"`
	Role         string    `json:"role"`
	CreatedAt    time.Time `json:"created_at"`
}

// Relay represents a self-hosted EasyTier relay node (analogous to a ZeroTier Moon).
type Relay struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	URI         string    `json:"uri"`
	Region      string    `json:"region"`
	IsDefault   bool      `json:"is_default"`
	Enabled     bool      `json:"enabled"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
}

// NetworkFlags controls EasyTier [flags] compiled for each authorized member.
type NetworkFlags struct {
	DefaultProtocol  string `json:"default_protocol"`
	EnableEncryption bool   `json:"enable_encryption"`
	EnableIPv6       bool   `json:"enable_ipv6"`
	MTU              int    `json:"mtu"`
	LatencyFirst     bool   `json:"latency_first"`
	EnableKCPProxy   bool   `json:"enable_kcp_proxy"`
	EnableQUICProxy  bool   `json:"enable_quic_proxy"`
	AcceptDNS        bool   `json:"accept_dns"`
	PrivateMode      bool   `json:"private_mode"`
	DisableP2P       bool   `json:"disable_p2p"`
	MultiThread      bool   `json:"multi_thread"`
}

// DefaultNetworkFlags returns safe defaults aligned with EasyTier v2.x.
func DefaultNetworkFlags() NetworkFlags {
	return NetworkFlags{
		DefaultProtocol:  "tcp",
		EnableEncryption: true,
		EnableIPv6:       true,
		MTU:              1380,
		LatencyFirst:     false,
		EnableKCPProxy:   false,
		EnableQUICProxy:  false,
		AcceptDNS:        false,
		PrivateMode:      false,
		DisableP2P:       false,
		MultiThread:      true,
	}
}

// ManagedRoute defines a subnet route exported via a specific member node.
type ManagedRoute struct {
	Target     string `json:"target"`
	MappedCIDR string `json:"mapped_cidr,omitempty"`
	ViaNodeID  string `json:"via_node_id,omitempty"`
	Comment    string `json:"comment,omitempty"`
}

// Network represents a ZeroTier-style virtual network backed by EasyTier.
type Network struct {
	ID              string         `json:"id"`
	Name            string         `json:"name"`
	Description     string         `json:"description"`
	Private         bool           `json:"private"`
	CIDR            string         `json:"cidr"`
	ETNetworkName   string         `json:"et_network_name"`
	ETNetworkSecret string         `json:"-"`
	RelayIDs        []string       `json:"relay_ids"`
	CustomPeers     []string       `json:"custom_peers"`
	ManagedRoutes   []ManagedRoute `json:"managed_routes"`
	Flags           NetworkFlags   `json:"flags"`
	Revision        int64          `json:"revision"`
	MemberCount     int            `json:"member_count"`
	AuthorizedCount int            `json:"authorized_count"`
	OnlineCount     int            `json:"online_count"`
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
}

// Node represents a physical/virtual client device identified by a 10-hex node_id.
type Node struct {
	NodeID       string    `json:"node_id"`
	SecretHash   string    `json:"-"`
	Hostname     string    `json:"hostname"`
	OS           string    `json:"os"`
	Arch         string    `json:"arch"`
	AppVersion   string    `json:"app_version"`
	LastIP       string    `json:"last_ip"`
	LastSeenAt   time.Time `json:"last_seen_at"`
	Online       bool      `json:"online"`
	NetworkCount int       `json:"network_count"`
	CreatedAt    time.Time `json:"created_at"`
}

// Member represents a Node's membership inside a specific Network.
type Member struct {
	NetworkID      string    `json:"network_id"`
	NodeID         string    `json:"node_id"`
	Name           string    `json:"name"`
	Description    string    `json:"description"`
	Authorized     bool      `json:"authorized"`
	Revoked        bool      `json:"revoked"`
	AssignedIP     string    `json:"assigned_ip"`
	ProxyCIDRs     []string  `json:"proxy_cidrs"`
	EnableExitNode bool      `json:"enable_exit_node"`
	Revision       int64     `json:"revision"`
	Hostname       string    `json:"hostname"`
	OS             string    `json:"os"`
	Arch           string    `json:"arch"`
	AppVersion     string    `json:"app_version"`
	LastIP         string    `json:"last_ip"`
	LastSeenAt     time.Time `json:"last_seen_at"`
	Online         bool      `json:"online"`
	RuntimeStatus  string    `json:"runtime_status"`
	PeerCount      int       `json:"peer_count"`
	JoinedAt       time.Time `json:"joined_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// ControllerInfo is returned publicly by GET /api/v1/controller/info.
type ControllerInfo struct {
	Version      string `json:"version"`
	ControllerID string `json:"controller_id"`
	Name         string `json:"name"`
	PublicURL    string `json:"public_url"`
	RelayCount   int    `json:"relay_count"`
}

// ControllerProfile is an importable profile replacing ZeroTier's binary planet file.
type ControllerProfile struct {
	Version       string   `json:"version"`
	ControllerID  string   `json:"controller_id"`
	ControllerURL string   `json:"controller_url"`
	Name          string   `json:"name"`
	DefaultRelays []string `json:"default_relays"`
	ExportedAt    string   `json:"exported_at"`
}

// Stats provides overview metrics for the admin console.
type Stats struct {
	ControllerID    string `json:"controller_id"`
	NetworkCount    int    `json:"network_count"`
	NodeCount       int    `json:"node_count"`
	OnlineNodes     int    `json:"online_nodes"`
	AuthorizedCount int    `json:"authorized_count"`
	PendingCount    int    `json:"pending_count"`
	RelayCount      int    `json:"relay_count"`
}

// MemberRuntime is reported optionally by clients during sync.
type MemberRuntime struct {
	Status    string `json:"status"`
	PeerCount int    `json:"peer_count"`
}

// DesiredNetworkRequest identifies one network the client wants to join/sync.
type DesiredNetworkRequest struct {
	NetworkID string         `json:"network_id"`
	Revision  int64          `json:"revision"`
	Runtime   *MemberRuntime `json:"runtime,omitempty"`
}

// ClientSyncRequest is sent by Desktop/CLI/Android clients to POST /api/v1/client/sync.
type ClientSyncRequest struct {
	NodeID          string                  `json:"node_id"`
	DeviceSecret    string                  `json:"device_secret"`
	Hostname        string                  `json:"hostname"`
	OS              string                  `json:"os"`
	Arch            string                  `json:"arch"`
	AppVersion      string                  `json:"app_version"`
	DesiredNetworks []DesiredNetworkRequest `json:"desired_networks"`
}

// ClientLeaveRequest is sent by clients to POST /api/v1/client/leave.
type ClientLeaveRequest struct {
	NodeID       string `json:"node_id"`
	DeviceSecret string `json:"device_secret"`
	NetworkID    string `json:"network_id"`
}

// SyncedNetworkConfig is returned per requested network in ClientSyncResponse.
// EasyTierTOML is ONLY populated when Status == "authorized".
type SyncedNetworkConfig struct {
	NetworkID     string         `json:"network_id"`
	Name          string         `json:"name,omitempty"`
	Status        string         `json:"status"` // authorized | pending_auth | revoked | not_found
	Revision      int64          `json:"revision"`
	CIDR          string         `json:"cidr,omitempty"`
	AssignedIP    string         `json:"assigned_ip,omitempty"`
	Routes        []ManagedRoute `json:"routes,omitempty"`
	Relays        []string       `json:"relays,omitempty"`
	EasyTierTOML  string         `json:"easytier_toml,omitempty"`
	Message       string         `json:"message,omitempty"`
	SecretChanged bool           `json:"secret_changed,omitempty"`
}

// ClientSyncResponse is returned by POST /api/v1/client/sync.
type ClientSyncResponse struct {
	ControllerID string                `json:"controller_id"`
	ServerTime   string                `json:"server_time"`
	SyncInterval int                   `json:"sync_interval"`
	Networks     []SyncedNetworkConfig `json:"networks"`
}
