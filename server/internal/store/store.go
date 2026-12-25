package store

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"time"

	"easyzt-server/internal/compiler"
	"easyzt-server/internal/model"
	"easyzt-server/internal/sqlite"
)

var (
	ErrNotFound            = errors.New("not found")
	ErrUnauthorized        = errors.New("unauthorized")
	ErrInvalidDeviceSecret = errors.New("invalid device secret for existing node_id")
	ErrInvalidInput        = errors.New("invalid input")
	ErrIPConflict          = errors.New("ip address already assigned in this network")
	ErrIPOutOfRange        = errors.New("ip address is outside the network CIDR")
	ErrCIDRExhausted       = errors.New("no free ip addresses remaining in network CIDR")
)

const onlineWindow = 90 * time.Second
const sessionTTL = 7 * 24 * time.Hour

// Store manages all persistent state for easyzt-server.
type Store struct {
	db *sqlite.DB
}

// Open opens the SQLite database, initializes schema, and returns a ready Store.
func Open(dbPath string) (*Store, error) {
	db, err := sqlite.Open(dbPath)
	if err != nil {
		return nil, err
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the underlying database.
func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS users (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	username      TEXT NOT NULL UNIQUE,
	password_hash TEXT NOT NULL,
	role          TEXT NOT NULL DEFAULT 'admin',
	created_at    INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS sessions (
	token      TEXT PRIMARY KEY,
	user_id    INTEGER NOT NULL,
	expires_at INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS relays (
	id          TEXT PRIMARY KEY,
	name        TEXT NOT NULL,
	uri         TEXT NOT NULL UNIQUE,
	region      TEXT NOT NULL DEFAULT 'default',
	is_default  INTEGER NOT NULL DEFAULT 1,
	enabled     INTEGER NOT NULL DEFAULT 1,
	description TEXT NOT NULL DEFAULT '',
	created_at  INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS networks (
	id                TEXT PRIMARY KEY,
	name              TEXT NOT NULL,
	description       TEXT NOT NULL DEFAULT '',
	private           INTEGER NOT NULL DEFAULT 1,
	cidr              TEXT NOT NULL,
	et_network_name   TEXT NOT NULL,
	et_network_secret TEXT NOT NULL,
	relay_ids_json    TEXT NOT NULL DEFAULT '[]',
	custom_peers_json TEXT NOT NULL DEFAULT '[]',
	routes_json       TEXT NOT NULL DEFAULT '[]',
	flags_json        TEXT NOT NULL,
	revision          INTEGER NOT NULL DEFAULT 1,
	created_at        INTEGER NOT NULL,
	updated_at        INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS nodes (
	node_id      TEXT PRIMARY KEY,
	secret_hash  TEXT NOT NULL,
	hostname     TEXT NOT NULL DEFAULT '',
	os           TEXT NOT NULL DEFAULT '',
	arch         TEXT NOT NULL DEFAULT '',
	app_version  TEXT NOT NULL DEFAULT '',
	last_ip      TEXT NOT NULL DEFAULT '',
	last_seen_at INTEGER NOT NULL,
	created_at   INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS members (
	network_id       TEXT NOT NULL,
	node_id          TEXT NOT NULL,
	name             TEXT NOT NULL DEFAULT '',
	description      TEXT NOT NULL DEFAULT '',
	authorized       INTEGER NOT NULL DEFAULT 0,
	revoked          INTEGER NOT NULL DEFAULT 0,
	assigned_ip      TEXT NOT NULL DEFAULT '',
	proxy_cidrs_json TEXT NOT NULL DEFAULT '[]',
	enable_exit_node INTEGER NOT NULL DEFAULT 0,
	revision         INTEGER NOT NULL DEFAULT 1,
	runtime_status   TEXT NOT NULL DEFAULT '',
	peer_count       INTEGER NOT NULL DEFAULT 0,
	joined_at        INTEGER NOT NULL,
	updated_at       INTEGER NOT NULL,
	PRIMARY KEY(network_id, node_id),
	FOREIGN KEY(network_id) REFERENCES networks(id) ON DELETE CASCADE,
	FOREIGN KEY(node_id) REFERENCES nodes(node_id) ON DELETE CASCADE
);
`
	return s.db.Exec(schema)
}

// Bootstrap ensures controller_id, controller_name, default admin account, and optional initial relay exist.
func (s *Store) Bootstrap(adminUser, adminPass, controllerName, defaultRelay string) error {
	if _, err := s.getSetting("controller_id"); errors.Is(err, ErrNotFound) {
		id, err := randomHex(5) // 10 hex chars
		if err != nil {
			return err
		}
		if err := s.setSetting("controller_id", id); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}

	if controllerName == "" {
		controllerName = "EasyZT Self-Hosted Controller"
	}
	if _, err := s.getSetting("controller_name"); errors.Is(err, ErrNotFound) {
		if err := s.setSetting("controller_name", controllerName); err != nil {
			return err
		}
	}

	row, err := s.db.QueryRow("SELECT COUNT(*) FROM users")
	if err != nil {
		return err
	}
	if row.Int64(0) == 0 {
		if adminUser == "" {
			adminUser = "admin"
		}
		if adminPass == "" {
			adminPass = "admin123"
		}
		hash, err := hashPassword(adminPass)
		if err != nil {
			return err
		}
		now := time.Now().Unix()
		if err := s.db.Exec(
			"INSERT INTO users(username, password_hash, role, created_at) VALUES(?, ?, 'admin', ?)",
			adminUser, hash, now,
		); err != nil {
			return err
		}
	}

	if strings.TrimSpace(defaultRelay) != "" {
		rc, err := s.db.QueryRow("SELECT COUNT(*) FROM relays")
		if err != nil {
			return err
		}
		if rc.Int64(0) == 0 {
			_, err := s.CreateRelay(RelayInput{
				Name:        "Default Relay",
				URI:         strings.TrimSpace(defaultRelay),
				Region:      "self-hosted",
				IsDefault:   true,
				Enabled:     true,
				Description: "Auto-bootstrapped EasyTier relay node",
			})
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) getSetting(key string) (string, error) {
	row, err := s.db.QueryRow("SELECT value FROM settings WHERE key = ?", key)
	if errors.Is(err, sqlite.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return row.String(0), nil
}

func (s *Store) setSetting(key, value string) error {
	return s.db.Exec(
		"INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
		key, value,
	)
}

func (s *Store) ControllerID() (string, error) {
	return s.getSetting("controller_id")
}

func (s *Store) ControllerName() (string, error) {
	name, err := s.getSetting("controller_name")
	if err != nil {
		return "EasyZT Controller", nil
	}
	return name, nil
}

// --- Authentication & Sessions ---

func (s *Store) Authenticate(username, password string) (model.User, string, error) {
	row, err := s.db.QueryRow(
		"SELECT id, username, password_hash, role, created_at FROM users WHERE username = ?",
		strings.TrimSpace(username),
	)
	if errors.Is(err, sqlite.ErrNoRows) {
		return model.User{}, "", ErrUnauthorized
	}
	if err != nil {
		return model.User{}, "", err
	}
	u := model.User{
		ID:           row.Int64(0),
		Username:     row.String(1),
		PasswordHash: row.String(2),
		Role:         row.String(3),
		CreatedAt:    time.Unix(row.Int64(4), 0).UTC(),
	}
	if !verifyPassword(password, u.PasswordHash) {
		return model.User{}, "", ErrUnauthorized
	}
	token, err := randomHex(32)
	if err != nil {
		return model.User{}, "", err
	}
	now := time.Now()
	if err := s.db.Exec(
		"INSERT INTO sessions(token, user_id, expires_at, created_at) VALUES(?, ?, ?, ?)",
		token, u.ID, now.Add(sessionTTL).Unix(), now.Unix(),
	); err != nil {
		return model.User{}, "", err
	}
	return u, token, nil
}

func (s *Store) GetSessionUser(token string) (model.User, error) {
	if token == "" {
		return model.User{}, ErrUnauthorized
	}
	row, err := s.db.QueryRow(`
		SELECT u.id, u.username, u.role, u.created_at, s.expires_at
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.token = ?`, token,
	)
	if errors.Is(err, sqlite.ErrNoRows) {
		return model.User{}, ErrUnauthorized
	}
	if err != nil {
		return model.User{}, err
	}
	if row.Int64(4) < time.Now().Unix() {
		_ = s.DeleteSession(token)
		return model.User{}, ErrUnauthorized
	}
	return model.User{
		ID:        row.Int64(0),
		Username:  row.String(1),
		Role:      row.String(2),
		CreatedAt: time.Unix(row.Int64(3), 0).UTC(),
	}, nil
}

func (s *Store) DeleteSession(token string) error {
	return s.db.Exec("DELETE FROM sessions WHERE token = ?", token)
}

func (s *Store) ChangePassword(userID int64, currentPass, newPass string) error {
	if len(newPass) < 6 {
		return fmt.Errorf("%w: password must be at least 6 characters", ErrInvalidInput)
	}
	row, err := s.db.QueryRow("SELECT password_hash FROM users WHERE id = ?", userID)
	if errors.Is(err, sqlite.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if !verifyPassword(currentPass, row.String(0)) {
		return ErrUnauthorized
	}
	hash, err := hashPassword(newPass)
	if err != nil {
		return err
	}
	return s.db.Exec("UPDATE users SET password_hash = ? WHERE id = ?", hash, userID)
}

// --- Relays ---

type RelayInput struct {
	Name        string `json:"name"`
	URI         string `json:"uri"`
	Region      string `json:"region"`
	IsDefault   bool   `json:"is_default"`
	Enabled     bool   `json:"enabled"`
	Description string `json:"description"`
}

func (s *Store) CreateRelay(in RelayInput) (model.Relay, error) {
	uri := strings.TrimSpace(in.URI)
	if !isValidPeerURI(uri) {
		return model.Relay{}, fmt.Errorf("%w: invalid relay URI %q (expected tcp://, udp://, ws://, wss://, quic://, wg://)", ErrInvalidInput, uri)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = uri
	}
	region := strings.TrimSpace(in.Region)
	if region == "" {
		region = "default"
	}
	id, err := randomHex(6)
	if err != nil {
		return model.Relay{}, err
	}
	now := time.Now().UTC()
	if err := s.db.Exec(
		"INSERT INTO relays(id, name, uri, region, is_default, enabled, description, created_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?)",
		id, name, uri, region, in.IsDefault, in.Enabled, strings.TrimSpace(in.Description), now.Unix(),
	); err != nil {
		return model.Relay{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	return model.Relay{
		ID:          id,
		Name:        name,
		URI:         uri,
		Region:      region,
		IsDefault:   in.IsDefault,
		Enabled:     in.Enabled,
		Description: strings.TrimSpace(in.Description),
		CreatedAt:   now,
	}, nil
}

func (s *Store) ListRelays() ([]model.Relay, error) {
	rows, err := s.db.Query(
		"SELECT id, name, uri, region, is_default, enabled, description, created_at FROM relays ORDER BY is_default DESC, created_at ASC",
	)
	if err != nil {
		return nil, err
	}
	out := make([]model.Relay, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.Relay{
			ID:          r.String(0),
			Name:        r.String(1),
			URI:         r.String(2),
			Region:      r.String(3),
			IsDefault:   r.Bool(4),
			Enabled:     r.Bool(5),
			Description: r.String(6),
			CreatedAt:   time.Unix(r.Int64(7), 0).UTC(),
		})
	}
	return out, nil
}

func (s *Store) DefaultRelayURIs() ([]string, error) {
	rows, err := s.db.Query("SELECT uri FROM relays WHERE enabled = 1 AND is_default = 1 ORDER BY created_at ASC")
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.String(0))
	}
	return out, nil
}

type RelayPatch struct {
	Name        *string `json:"name"`
	URI         *string `json:"uri"`
	Region      *string `json:"region"`
	IsDefault   *bool   `json:"is_default"`
	Enabled     *bool   `json:"enabled"`
	Description *string `json:"description"`
}

func (s *Store) UpdateRelay(id string, p RelayPatch) (model.Relay, error) {
	row, err := s.db.QueryRow(
		"SELECT id, name, uri, region, is_default, enabled, description, created_at FROM relays WHERE id = ?", id,
	)
	if errors.Is(err, sqlite.ErrNoRows) {
		return model.Relay{}, ErrNotFound
	}
	if err != nil {
		return model.Relay{}, err
	}
	r := model.Relay{
		ID:          row.String(0),
		Name:        row.String(1),
		URI:         row.String(2),
		Region:      row.String(3),
		IsDefault:   row.Bool(4),
		Enabled:     row.Bool(5),
		Description: row.String(6),
		CreatedAt:   time.Unix(row.Int64(7), 0).UTC(),
	}
	if p.Name != nil && strings.TrimSpace(*p.Name) != "" {
		r.Name = strings.TrimSpace(*p.Name)
	}
	if p.URI != nil {
		uri := strings.TrimSpace(*p.URI)
		if !isValidPeerURI(uri) {
			return model.Relay{}, fmt.Errorf("%w: invalid relay URI %q", ErrInvalidInput, uri)
		}
		r.URI = uri
	}
	if p.Region != nil {
		r.Region = strings.TrimSpace(*p.Region)
	}
	if p.IsDefault != nil {
		r.IsDefault = *p.IsDefault
	}
	if p.Enabled != nil {
		r.Enabled = *p.Enabled
	}
	if p.Description != nil {
		r.Description = strings.TrimSpace(*p.Description)
	}
	if err := s.db.Exec(
		"UPDATE relays SET name = ?, uri = ?, region = ?, is_default = ?, enabled = ?, description = ? WHERE id = ?",
		r.Name, r.URI, r.Region, r.IsDefault, r.Enabled, r.Description, r.ID,
	); err != nil {
		return model.Relay{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	return r, nil
}

func (s *Store) DeleteRelay(id string) error {
	row, err := s.db.QueryRow("SELECT COUNT(*) FROM relays WHERE id = ?", id)
	if err != nil {
		return err
	}
	if row.Int64(0) == 0 {
		return ErrNotFound
	}
	return s.db.Exec("DELETE FROM relays WHERE id = ?", id)
}

// --- Networks ---

type NetworkCreateInput struct {
	Name          string               `json:"name"`
	Description   string               `json:"description"`
	Private       *bool                `json:"private"`
	CIDR          string               `json:"cidr"`
	RelayIDs      []string             `json:"relay_ids"`
	CustomPeers   []string             `json:"custom_peers"`
	ManagedRoutes []model.ManagedRoute `json:"managed_routes"`
	Flags         *model.NetworkFlags  `json:"flags"`
}

func (s *Store) CreateNetwork(in NetworkCreateInput) (model.Network, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return model.Network{}, fmt.Errorf("%w: network name is required", ErrInvalidInput)
	}
	cidrStr := strings.TrimSpace(in.CIDR)
	if cidrStr == "" {
		cidrStr = "10.144.0.0/24"
	}
	prefix, err := netip.ParsePrefix(cidrStr)
	if err != nil || !prefix.Addr().Is4() || prefix.Bits() < 8 || prefix.Bits() > 30 {
		return model.Network{}, fmt.Errorf("%w: invalid IPv4 CIDR %q (expected /8 to /30)", ErrInvalidInput, cidrStr)
	}
	cidrStr = prefix.Masked().String()

	private := true
	if in.Private != nil {
		private = *in.Private
	}

	ctrlID, err := s.ControllerID()
	if err != nil {
		return model.Network{}, err
	}
	suffix, err := randomHex(3) // 6 hex chars -> 16-hex total Network ID
	if err != nil {
		return model.Network{}, err
	}
	networkID := ctrlID + suffix
	etSecret, err := randomHex(32)
	if err != nil {
		return model.Network{}, err
	}
	etName := "ezt-" + networkID

	flags := model.DefaultNetworkFlags()
	if in.Flags != nil {
		flags = normalizeFlags(*in.Flags)
	}

	relayIDs := cleanStringSlice(in.RelayIDs)
	customPeers := cleanStringSlice(in.CustomPeers)
	routes := in.ManagedRoutes
	if routes == nil {
		routes = []model.ManagedRoute{}
	}

	relayJSON, _ := json.Marshal(relayIDs)
	peersJSON, _ := json.Marshal(customPeers)
	routesJSON, _ := json.Marshal(routes)
	flagsJSON, _ := json.Marshal(flags)
	now := time.Now().UTC()

	if err := s.db.Exec(`
		INSERT INTO networks(
			id, name, description, private, cidr, et_network_name, et_network_secret,
			relay_ids_json, custom_peers_json, routes_json, flags_json, revision, created_at, updated_at
		) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?)`,
		networkID, name, strings.TrimSpace(in.Description), private, cidrStr, etName, etSecret,
		string(relayJSON), string(peersJSON), string(routesJSON), string(flagsJSON),
		now.Unix(), now.Unix(),
	); err != nil {
		return model.Network{}, err
	}
	return s.GetNetwork(networkID)
}

func (s *Store) ListNetworks() ([]model.Network, error) {
	rows, err := s.db.Query(`
		SELECT id, name, description, private, cidr, et_network_name, et_network_secret,
		       relay_ids_json, custom_peers_json, routes_json, flags_json, revision, created_at, updated_at
		FROM networks ORDER BY created_at DESC`,
	)
	if err != nil {
		return nil, err
	}
	out := make([]model.Network, 0, len(rows))
	for _, r := range rows {
		n := decodeNetworkRow(r)
		s.populateNetworkCounts(&n)
		out = append(out, n)
	}
	return out, nil
}

func (s *Store) GetNetwork(id string) (model.Network, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	row, err := s.db.QueryRow(`
		SELECT id, name, description, private, cidr, et_network_name, et_network_secret,
		       relay_ids_json, custom_peers_json, routes_json, flags_json, revision, created_at, updated_at
		FROM networks WHERE id = ?`, id,
	)
	if errors.Is(err, sqlite.ErrNoRows) {
		return model.Network{}, ErrNotFound
	}
	if err != nil {
		return model.Network{}, err
	}
	n := decodeNetworkRow(row)
	s.populateNetworkCounts(&n)
	return n, nil
}

type NetworkPatch struct {
	Name          *string              `json:"name"`
	Description   *string              `json:"description"`
	Private       *bool                `json:"private"`
	CIDR          *string              `json:"cidr"`
	RelayIDs      *[]string            `json:"relay_ids"`
	CustomPeers   *[]string            `json:"custom_peers"`
	ManagedRoutes *[]model.ManagedRoute `json:"managed_routes"`
	Flags         *model.NetworkFlags  `json:"flags"`
}

func (s *Store) UpdateNetwork(id string, p NetworkPatch) (model.Network, error) {
	n, err := s.GetNetwork(id)
	if err != nil {
		return model.Network{}, err
	}
	bumpRev := false
	if p.Name != nil {
		if strings.TrimSpace(*p.Name) == "" {
			return model.Network{}, fmt.Errorf("%w: network name cannot be empty", ErrInvalidInput)
		}
		n.Name = strings.TrimSpace(*p.Name)
	}
	if p.Description != nil {
		n.Description = strings.TrimSpace(*p.Description)
	}
	if p.Private != nil {
		n.Private = *p.Private
	}
	if p.CIDR != nil {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(*p.CIDR))
		if err != nil || !prefix.Addr().Is4() || prefix.Bits() < 8 || prefix.Bits() > 30 {
			return model.Network{}, fmt.Errorf("%w: invalid IPv4 CIDR %q", ErrInvalidInput, *p.CIDR)
		}
		if prefix.Masked().String() != n.CIDR {
			n.CIDR = prefix.Masked().String()
			bumpRev = true
		}
	}
	if p.RelayIDs != nil {
		n.RelayIDs = cleanStringSlice(*p.RelayIDs)
		bumpRev = true
	}
	if p.CustomPeers != nil {
		n.CustomPeers = cleanStringSlice(*p.CustomPeers)
		bumpRev = true
	}
	if p.ManagedRoutes != nil {
		n.ManagedRoutes = *p.ManagedRoutes
		bumpRev = true
	}
	if p.Flags != nil {
		n.Flags = normalizeFlags(*p.Flags)
		bumpRev = true
	}
	if bumpRev {
		n.Revision++
	}
	relayJSON, _ := json.Marshal(n.RelayIDs)
	peersJSON, _ := json.Marshal(n.CustomPeers)
	routesJSON, _ := json.Marshal(n.ManagedRoutes)
	flagsJSON, _ := json.Marshal(n.Flags)
	now := time.Now().UTC()

	if err := s.db.Exec(`
		UPDATE networks SET name = ?, description = ?, private = ?, cidr = ?,
			relay_ids_json = ?, custom_peers_json = ?, routes_json = ?, flags_json = ?,
			revision = ?, updated_at = ?
		WHERE id = ?`,
		n.Name, n.Description, n.Private, n.CIDR,
		string(relayJSON), string(peersJSON), string(routesJSON), string(flagsJSON),
		n.Revision, now.Unix(), n.ID,
	); err != nil {
		return model.Network{}, err
	}
	return s.GetNetwork(n.ID)
}

func (s *Store) DeleteNetwork(id string) error {
	id = strings.ToLower(strings.TrimSpace(id))
	row, err := s.db.QueryRow("SELECT COUNT(*) FROM networks WHERE id = ?", id)
	if err != nil {
		return err
	}
	if row.Int64(0) == 0 {
		return ErrNotFound
	}
	return s.db.Exec("DELETE FROM networks WHERE id = ?", id)
}

func (s *Store) RotateNetworkSecret(id string) (model.Network, error) {
	n, err := s.GetNetwork(id)
	if err != nil {
		return model.Network{}, err
	}
	secret, err := randomHex(32)
	if err != nil {
		return model.Network{}, err
	}
	now := time.Now().UTC().Unix()
	if err := s.db.Exec(
		"UPDATE networks SET et_network_secret = ?, revision = revision + 1, updated_at = ? WHERE id = ?",
		secret, now, n.ID,
	); err != nil {
		return model.Network{}, err
	}
	return s.GetNetwork(n.ID)
}

// --- Nodes & Members ---

func (s *Store) ListNodes() ([]model.Node, error) {
	rows, err := s.db.Query(`
		SELECT n.node_id, n.hostname, n.os, n.arch, n.app_version, n.last_ip, n.last_seen_at, n.created_at,
		       COUNT(m.network_id)
		FROM nodes n
		LEFT JOIN members m ON m.node_id = n.node_id
		GROUP BY n.node_id
		ORDER BY n.last_seen_at DESC`,
	)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := make([]model.Node, 0, len(rows))
	for _, r := range rows {
		lastSeen := time.Unix(r.Int64(6), 0).UTC()
		out = append(out, model.Node{
			NodeID:       r.String(0),
			Hostname:     r.String(1),
			OS:           r.String(2),
			Arch:         r.String(3),
			AppVersion:   r.String(4),
			LastIP:       r.String(5),
			LastSeenAt:   lastSeen,
			Online:       now.Sub(lastSeen) <= onlineWindow,
			CreatedAt:    time.Unix(r.Int64(7), 0).UTC(),
			NetworkCount: int(r.Int64(8)),
		})
	}
	return out, nil
}

func (s *Store) ListMembers(networkID string) ([]model.Member, error) {
	networkID = strings.ToLower(strings.TrimSpace(networkID))
	rows, err := s.db.Query(`
		SELECT m.network_id, m.node_id, m.name, m.description, m.authorized, m.revoked,
		       m.assigned_ip, m.proxy_cidrs_json, m.enable_exit_node, m.revision,
		       m.runtime_status, m.peer_count, m.joined_at, m.updated_at,
		       n.hostname, n.os, n.arch, n.app_version, n.last_ip, n.last_seen_at
		FROM members m
		JOIN nodes n ON n.node_id = m.node_id
		WHERE m.network_id = ?
		ORDER BY m.authorized DESC, m.joined_at ASC`, networkID,
	)
	if err != nil {
		return nil, err
	}
	out := make([]model.Member, 0, len(rows))
	for _, r := range rows {
		out = append(out, decodeMemberRow(r))
	}
	return out, nil
}

func (s *Store) GetMember(networkID, nodeID string) (model.Member, error) {
	networkID = strings.ToLower(strings.TrimSpace(networkID))
	nodeID = strings.ToLower(strings.TrimSpace(nodeID))
	row, err := s.db.QueryRow(`
		SELECT m.network_id, m.node_id, m.name, m.description, m.authorized, m.revoked,
		       m.assigned_ip, m.proxy_cidrs_json, m.enable_exit_node, m.revision,
		       m.runtime_status, m.peer_count, m.joined_at, m.updated_at,
		       n.hostname, n.os, n.arch, n.app_version, n.last_ip, n.last_seen_at
		FROM members m
		JOIN nodes n ON n.node_id = m.node_id
		WHERE m.network_id = ? AND m.node_id = ?`, networkID, nodeID,
	)
	if errors.Is(err, sqlite.ErrNoRows) {
		return model.Member{}, ErrNotFound
	}
	if err != nil {
		return model.Member{}, err
	}
	return decodeMemberRow(row), nil
}

type MemberPatch struct {
	Name           *string   `json:"name"`
	Description    *string   `json:"description"`
	Authorized     *bool     `json:"authorized"`
	Revoked        *bool     `json:"revoked"`
	AssignedIP     *string   `json:"assigned_ip"`
	ProxyCIDRs     *[]string `json:"proxy_cidrs"`
	EnableExitNode *bool     `json:"enable_exit_node"`
}

func (s *Store) UpdateMember(networkID, nodeID string, p MemberPatch) (model.Member, error) {
	networkID = strings.ToLower(strings.TrimSpace(networkID))
	nodeID = strings.ToLower(strings.TrimSpace(nodeID))

	err := s.db.WithTx(func(tx *sqlite.Tx) error {
		nrow, err := tx.QueryRow("SELECT cidr FROM networks WHERE id = ?", networkID)
		if errors.Is(err, sqlite.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		cidr := nrow.String(0)

		mrow, err := tx.QueryRow(`
			SELECT name, description, authorized, revoked, assigned_ip, proxy_cidrs_json, enable_exit_node, revision
			FROM members WHERE network_id = ? AND node_id = ?`, networkID, nodeID,
		)
		if errors.Is(err, sqlite.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}

		name := mrow.String(0)
		desc := mrow.String(1)
		authorized := mrow.Bool(2)
		revoked := mrow.Bool(3)
		assignedIP := mrow.String(4)
		var proxyCIDRs []string
		_ = json.Unmarshal([]byte(mrow.String(5)), &proxyCIDRs)
		enableExit := mrow.Bool(6)
		rev := mrow.Int64(7)

		if p.Name != nil {
			name = strings.TrimSpace(*p.Name)
		}
		if p.Description != nil {
			desc = strings.TrimSpace(*p.Description)
		}
		if p.Revoked != nil {
			revoked = *p.Revoked
			if revoked {
				authorized = false
			}
		}
		if p.Authorized != nil {
			authorized = *p.Authorized
			if authorized {
				revoked = false
			}
		}
		if p.ProxyCIDRs != nil {
			cleaned := cleanStringSlice(*p.ProxyCIDRs)
			for _, c := range cleaned {
				if _, err := netip.ParsePrefix(c); err != nil {
					return fmt.Errorf("%w: invalid proxy CIDR %q", ErrInvalidInput, c)
				}
			}
			proxyCIDRs = cleaned
		}
		if p.EnableExitNode != nil {
			enableExit = *p.EnableExitNode
		}
		if p.AssignedIP != nil {
			candidate := strings.TrimSpace(*p.AssignedIP)
			if candidate != "" {
				addr, err := netip.ParseAddr(candidate)
				if err != nil || !addr.Is4() {
					return fmt.Errorf("%w: invalid IPv4 address %q", ErrInvalidInput, candidate)
				}
				prefix, _ := netip.ParsePrefix(cidr)
				if !prefix.Contains(addr) {
					return ErrIPOutOfRange
				}
				used, err := usedIPsTx(tx, networkID, nodeID)
				if err != nil {
					return err
				}
				if used[addr.String()] {
					return ErrIPConflict
				}
				assignedIP = addr.String()
			} else {
				assignedIP = ""
			}
		}
		// Automatically allocate IP when authorizing a member without one.
		if authorized && assignedIP == "" {
			used, err := usedIPsTx(tx, networkID, nodeID)
			if err != nil {
				return err
			}
			allocated, err := AllocateIP(cidr, used)
			if err != nil {
				return err
			}
			assignedIP = allocated
		}

		rev++
		proxyJSON, _ := json.Marshal(proxyCIDRs)
		now := time.Now().UTC().Unix()
		return tx.Exec(`
			UPDATE members SET name = ?, description = ?, authorized = ?, revoked = ?,
				assigned_ip = ?, proxy_cidrs_json = ?, enable_exit_node = ?, revision = ?, updated_at = ?
			WHERE network_id = ? AND node_id = ?`,
			name, desc, authorized, revoked, assignedIP, string(proxyJSON), enableExit, rev, now, networkID, nodeID,
		)
	})
	if err != nil {
		return model.Member{}, err
	}
	return s.GetMember(networkID, nodeID)
}

func (s *Store) DeleteMember(networkID, nodeID string) error {
	networkID = strings.ToLower(strings.TrimSpace(networkID))
	nodeID = strings.ToLower(strings.TrimSpace(nodeID))
	row, err := s.db.QueryRow("SELECT COUNT(*) FROM members WHERE network_id = ? AND node_id = ?", networkID, nodeID)
	if err != nil {
		return err
	}
	if row.Int64(0) == 0 {
		return ErrNotFound
	}
	return s.db.Exec("DELETE FROM members WHERE network_id = ? AND node_id = ?", networkID, nodeID)
}

// CompileMemberConfig returns the compiled EasyTier TOML for an authorized member.
func (s *Store) CompileMemberConfig(networkID, nodeID string) (string, error) {
	netObj, err := s.GetNetwork(networkID)
	if err != nil {
		return "", err
	}
	member, err := s.GetMember(networkID, nodeID)
	if err != nil {
		return "", err
	}
	if !member.Authorized || member.Revoked {
		return "", fmt.Errorf("%w: member is not authorized", ErrUnauthorized)
	}
	peers, err := s.resolvePeerURIs(netObj)
	if err != nil {
		return "", err
	}
	return compiler.CompileTOML(compiler.CompileOptions{
		Network:  netObj,
		Member:   member,
		PeerURIs: peers,
	})
}

// --- Client Sync & Leave ---

func (s *Store) SyncClient(req model.ClientSyncRequest, remoteIP string) (model.ClientSyncResponse, error) {
	nodeID := strings.ToLower(strings.TrimSpace(req.NodeID))
	if !isHexLen(nodeID, 10) {
		return model.ClientSyncResponse{}, fmt.Errorf("%w: node_id must be 10 hex characters", ErrInvalidInput)
	}
	if len(strings.TrimSpace(req.DeviceSecret)) < 16 {
		return model.ClientSyncResponse{}, fmt.Errorf("%w: device_secret must be at least 16 characters", ErrInvalidInput)
	}

	ctrlID, err := s.ControllerID()
	if err != nil {
		return model.ClientSyncResponse{}, err
	}

	now := time.Now().UTC()
	var results []model.SyncedNetworkConfig

	err = s.db.WithTx(func(tx *sqlite.Tx) error {
		if err := upsertAndVerifyNodeTx(tx, nodeID, req.DeviceSecret, req.Hostname, req.OS, req.Arch, req.AppVersion, remoteIP, now.Unix()); err != nil {
			return err
		}

		allRelays, err := loadEnabledRelaysTx(tx)
		if err != nil {
			return err
		}

		results = make([]model.SyncedNetworkConfig, 0, len(req.DesiredNetworks))
		for _, desired := range req.DesiredNetworks {
			netID := strings.ToLower(strings.TrimSpace(desired.NetworkID))
			if !isHexLen(netID, 16) {
				results = append(results, model.SyncedNetworkConfig{
					NetworkID: netID,
					Status:    "not_found",
					Message:   "network_id must be 16 hexadecimal characters",
				})
				continue
			}

			nrow, err := tx.QueryRow(`
				SELECT id, name, description, private, cidr, et_network_name, et_network_secret,
				       relay_ids_json, custom_peers_json, routes_json, flags_json, revision, created_at, updated_at
				FROM networks WHERE id = ?`, netID,
			)
			if errors.Is(err, sqlite.ErrNoRows) {
				results = append(results, model.SyncedNetworkConfig{
					NetworkID: netID,
					Status:    "not_found",
					Message:   "network does not exist on this controller",
				})
				continue
			}
			if err != nil {
				return err
			}
			netObj := decodeNetworkRow(nrow)

			mrow, err := tx.QueryRow(`
				SELECT name, description, authorized, revoked, assigned_ip, proxy_cidrs_json,
				       enable_exit_node, revision, runtime_status, peer_count, joined_at, updated_at
				FROM members WHERE network_id = ? AND node_id = ?`, netID, nodeID,
			)
			var member model.Member
			if errors.Is(err, sqlite.ErrNoRows) {
				authorized := !netObj.Private
				assignedIP := ""
				if authorized {
					used, err := usedIPsTx(tx, netID, nodeID)
					if err != nil {
						return err
					}
					if alloc, err := AllocateIP(netObj.CIDR, used); err == nil {
						assignedIP = alloc
					}
				}
				rtStatus := ""
				peerCount := 0
				if desired.Runtime != nil {
					rtStatus = desired.Runtime.Status
					peerCount = desired.Runtime.PeerCount
				}
				if err := tx.Exec(`
					INSERT INTO members(
						network_id, node_id, name, description, authorized, revoked,
						assigned_ip, proxy_cidrs_json, enable_exit_node, revision,
						runtime_status, peer_count, joined_at, updated_at
					) VALUES(?, ?, ?, '', ?, 0, ?, '[]', 0, 1, ?, ?, ?, ?)`,
					netID, nodeID, sanitizeShort(req.Hostname), authorized, assignedIP,
					rtStatus, peerCount, now.Unix(), now.Unix(),
				); err != nil {
					return err
				}
				member = model.Member{
					NetworkID:  netID,
					NodeID:     nodeID,
					Name:       sanitizeShort(req.Hostname),
					Hostname:   req.Hostname,
					Authorized: authorized,
					Revoked:    false,
					AssignedIP: assignedIP,
					Revision:   1,
				}
			} else if err != nil {
				return err
			} else {
				var proxyCIDRs []string
				_ = json.Unmarshal([]byte(mrow.String(5)), &proxyCIDRs)
				member = model.Member{
					NetworkID:      netID,
					NodeID:         nodeID,
					Name:           mrow.String(0),
					Description:    mrow.String(1),
					Authorized:     mrow.Bool(2),
					Revoked:        mrow.Bool(3),
					AssignedIP:     mrow.String(4),
					ProxyCIDRs:     proxyCIDRs,
					EnableExitNode: mrow.Bool(6),
					Revision:       mrow.Int64(7),
					Hostname:       req.Hostname,
				}
				if desired.Runtime != nil {
					if err := tx.Exec(
						"UPDATE members SET runtime_status = ?, peer_count = ? WHERE network_id = ? AND node_id = ?",
						desired.Runtime.Status, desired.Runtime.PeerCount, netID, nodeID,
					); err != nil {
						return err
					}
				}
			}

			effRev := netObj.Revision
			if member.Revision > effRev {
				effRev = member.Revision
			}

			if member.Revoked {
				results = append(results, model.SyncedNetworkConfig{
					NetworkID: netID,
					Name:      netObj.Name,
					Status:    "revoked",
					Revision:  effRev,
					Message:   "device access has been revoked by administrator",
				})
				continue
			}

			if !member.Authorized {
				results = append(results, model.SyncedNetworkConfig{
					NetworkID: netID,
					Name:      netObj.Name,
					Status:    "pending_auth",
					Revision:  effRev,
					Message:   "waiting for administrator authorization",
				})
				continue
			}

			// Ensure authorized members always have an IP assigned.
			if member.AssignedIP == "" {
				used, err := usedIPsTx(tx, netID, nodeID)
				if err != nil {
					return err
				}
				alloc, err := AllocateIP(netObj.CIDR, used)
				if err != nil {
					return err
				}
				member.AssignedIP = alloc
				effRev++
				if err := tx.Exec(
					"UPDATE members SET assigned_ip = ?, revision = revision + 1, updated_at = ? WHERE network_id = ? AND node_id = ?",
					alloc, now.Unix(), netID, nodeID,
				); err != nil {
					return err
				}
			}

			peers := resolvePeerURIsFromMap(netObj, allRelays)
			tomlText, err := compiler.CompileTOML(compiler.CompileOptions{
				Network:  netObj,
				Member:   member,
				PeerURIs: peers,
			})
			if err != nil {
				return err
			}

			results = append(results, model.SyncedNetworkConfig{
				NetworkID:    netID,
				Name:         netObj.Name,
				Status:       "authorized",
				Revision:     effRev,
				CIDR:         netObj.CIDR,
				AssignedIP:   member.AssignedIP,
				Routes:       netObj.ManagedRoutes,
				Relays:       peers,
				EasyTierTOML: tomlText,
			})
		}
		return nil
	})
	if err != nil {
		return model.ClientSyncResponse{}, err
	}

	return model.ClientSyncResponse{
		ControllerID: ctrlID,
		ServerTime:   now.Format(time.RFC3339),
		SyncInterval: 10,
		Networks:     results,
	}, nil
}

func (s *Store) LeaveClient(req model.ClientLeaveRequest, remoteIP string) error {
	nodeID := strings.ToLower(strings.TrimSpace(req.NodeID))
	netID := strings.ToLower(strings.TrimSpace(req.NetworkID))
	if !isHexLen(nodeID, 10) || !isHexLen(netID, 16) {
		return fmt.Errorf("%w: invalid node_id or network_id", ErrInvalidInput)
	}
	return s.db.WithTx(func(tx *sqlite.Tx) error {
		row, err := tx.QueryRow("SELECT secret_hash FROM nodes WHERE node_id = ?", nodeID)
		if errors.Is(err, sqlite.ErrNoRows) {
			return ErrUnauthorized
		}
		if err != nil {
			return err
		}
		if !verifySecretHash(req.DeviceSecret, row.String(0)) {
			return ErrInvalidDeviceSecret
		}
		_ = tx.Exec("UPDATE nodes SET last_seen_at = ?, last_ip = ? WHERE node_id = ?", time.Now().UTC().Unix(), remoteIP, nodeID)
		return tx.Exec("DELETE FROM members WHERE network_id = ? AND node_id = ?", netID, nodeID)
	})
}

func (s *Store) Stats() (model.Stats, error) {
	ctrlID, _ := s.ControllerID()
	var st model.Stats
	st.ControllerID = ctrlID
	if r, err := s.db.QueryRow("SELECT COUNT(*) FROM networks"); err == nil {
		st.NetworkCount = int(r.Int64(0))
	}
	if r, err := s.db.QueryRow("SELECT COUNT(*) FROM nodes"); err == nil {
		st.NodeCount = int(r.Int64(0))
	}
	cutoff := time.Now().Add(-onlineWindow).Unix()
	if r, err := s.db.QueryRow("SELECT COUNT(*) FROM nodes WHERE last_seen_at >= ?", cutoff); err == nil {
		st.OnlineNodes = int(r.Int64(0))
	}
	if r, err := s.db.QueryRow("SELECT COUNT(*) FROM members WHERE authorized = 1 AND revoked = 0"); err == nil {
		st.AuthorizedCount = int(r.Int64(0))
	}
	if r, err := s.db.QueryRow("SELECT COUNT(*) FROM members WHERE authorized = 0 AND revoked = 0"); err == nil {
		st.PendingCount = int(r.Int64(0))
	}
	if r, err := s.db.QueryRow("SELECT COUNT(*) FROM relays WHERE enabled = 1"); err == nil {
		st.RelayCount = int(r.Int64(0))
	}
	return st, nil
}

// --- Helpers ---

func upsertAndVerifyNodeTx(tx *sqlite.Tx, nodeID, secret, hostname, osName, arch, appVersion, remoteIP string, now int64) error {
	row, err := tx.QueryRow("SELECT secret_hash FROM nodes WHERE node_id = ?", nodeID)
	if errors.Is(err, sqlite.ErrNoRows) {
		hash := hashDeviceSecret(secret)
		return tx.Exec(`
			INSERT INTO nodes(node_id, secret_hash, hostname, os, arch, app_version, last_ip, last_seen_at, created_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			nodeID, hash, sanitizeShort(hostname), sanitizeShort(osName), sanitizeShort(arch), sanitizeShort(appVersion), remoteIP, now, now,
		)
	}
	if err != nil {
		return err
	}
	if !verifySecretHash(secret, row.String(0)) {
		return ErrInvalidDeviceSecret
	}
	return tx.Exec(`
		UPDATE nodes SET hostname = ?, os = ?, arch = ?, app_version = ?, last_ip = ?, last_seen_at = ?
		WHERE node_id = ?`,
		sanitizeShort(hostname), sanitizeShort(osName), sanitizeShort(arch), sanitizeShort(appVersion), remoteIP, now, nodeID,
	)
}

func loadEnabledRelaysTx(tx *sqlite.Tx) ([]model.Relay, error) {
	rows, err := tx.Query("SELECT id, uri, is_default FROM relays WHERE enabled = 1 ORDER BY created_at ASC")
	if err != nil {
		return nil, err
	}
	out := make([]model.Relay, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.Relay{
			ID:        r.String(0),
			URI:       r.String(1),
			IsDefault: r.Bool(2),
		})
	}
	return out, nil
}

func (s *Store) resolvePeerURIs(netObj model.Network) ([]string, error) {
	rows, err := s.db.Query("SELECT id, uri, is_default FROM relays WHERE enabled = 1 ORDER BY created_at ASC")
	if err != nil {
		return nil, err
	}
	relays := make([]model.Relay, 0, len(rows))
	for _, r := range rows {
		relays = append(relays, model.Relay{
			ID:        r.String(0),
			URI:       r.String(1),
			IsDefault: r.Bool(2),
		})
	}
	return resolvePeerURIsFromMap(netObj, relays), nil
}

func resolvePeerURIsFromMap(netObj model.Network, enabledRelays []model.Relay) []string {
	byID := make(map[string]string, len(enabledRelays))
	defaults := make([]string, 0, len(enabledRelays))
	for _, r := range enabledRelays {
		byID[r.ID] = r.URI
		if r.IsDefault {
			defaults = append(defaults, r.URI)
		}
	}
	seen := make(map[string]struct{})
	add := func(u string) {
		u = strings.TrimSpace(u)
		if u != "" {
			seen[u] = struct{}{}
		}
	}
	if len(netObj.RelayIDs) > 0 {
		for _, id := range netObj.RelayIDs {
			if uri, ok := byID[id]; ok {
				add(uri)
			}
		}
	} else {
		for _, uri := range defaults {
			add(uri)
		}
	}
	for _, custom := range netObj.CustomPeers {
		add(custom)
	}
	out := make([]string, 0, len(seen))
	for u := range seen {
		out = append(out, u)
	}
	sort.Strings(out)
	return out
}

func usedIPsTx(tx *sqlite.Tx, networkID, excludeNodeID string) (map[string]bool, error) {
	rows, err := tx.Query(
		"SELECT assigned_ip FROM members WHERE network_id = ? AND node_id != ? AND assigned_ip != ''",
		networkID, excludeNodeID,
	)
	if err != nil {
		return nil, err
	}
	used := make(map[string]bool, len(rows))
	for _, r := range rows {
		used[r.String(0)] = true
	}
	return used, nil
}

// AllocateIP picks the lowest unused usable host IPv4 address within cidr.
func AllocateIP(cidr string, used map[string]bool) (string, error) {
	prefix, err := netip.ParsePrefix(strings.TrimSpace(cidr))
	if err != nil || !prefix.Addr().Is4() {
		return "", fmt.Errorf("%w: invalid IPv4 CIDR %q", ErrInvalidInput, cidr)
	}
	masked := prefix.Masked()
	netAddr := masked.Addr()
	// Compute broadcast address for IPv4.
	b := netAddr.As4()
	hostBits := 32 - masked.Bits()
	if hostBits < 2 {
		return "", ErrCIDRExhausted
	}
	totalHosts := uint64(1) << hostBits
	base := uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])

	for i := uint64(1); i < totalHosts-1; i++ {
		val := base + uint32(i)
		cand := netip.AddrFrom4([4]byte{
			byte(val >> 24),
			byte(val >> 16),
			byte(val >> 8),
			byte(val),
		}).String()
		if !used[cand] {
			return cand, nil
		}
	}
	return "", ErrCIDRExhausted
}

func (s *Store) populateNetworkCounts(n *model.Network) {
	cutoff := time.Now().Add(-onlineWindow).Unix()
	if r, err := s.db.QueryRow("SELECT COUNT(*) FROM members WHERE network_id = ?", n.ID); err == nil {
		n.MemberCount = int(r.Int64(0))
	}
	if r, err := s.db.QueryRow("SELECT COUNT(*) FROM members WHERE network_id = ? AND authorized = 1 AND revoked = 0", n.ID); err == nil {
		n.AuthorizedCount = int(r.Int64(0))
	}
	if r, err := s.db.QueryRow(`
		SELECT COUNT(*) FROM members m
		JOIN nodes nd ON nd.node_id = m.node_id
		WHERE m.network_id = ? AND nd.last_seen_at >= ?`, n.ID, cutoff,
	); err == nil {
		n.OnlineCount = int(r.Int64(0))
	}
}

func decodeNetworkRow(r sqlite.Row) model.Network {
	var n model.Network
	n.ID = r.String(0)
	n.Name = r.String(1)
	n.Description = r.String(2)
	n.Private = r.Bool(3)
	n.CIDR = r.String(4)
	n.ETNetworkName = r.String(5)
	n.ETNetworkSecret = r.String(6)
	_ = json.Unmarshal([]byte(r.String(7)), &n.RelayIDs)
	_ = json.Unmarshal([]byte(r.String(8)), &n.CustomPeers)
	_ = json.Unmarshal([]byte(r.String(9)), &n.ManagedRoutes)
	n.Flags = model.DefaultNetworkFlags()
	_ = json.Unmarshal([]byte(r.String(10)), &n.Flags)
	if n.RelayIDs == nil {
		n.RelayIDs = []string{}
	}
	if n.CustomPeers == nil {
		n.CustomPeers = []string{}
	}
	if n.ManagedRoutes == nil {
		n.ManagedRoutes = []model.ManagedRoute{}
	}
	n.Revision = r.Int64(11)
	n.CreatedAt = time.Unix(r.Int64(12), 0).UTC()
	n.UpdatedAt = time.Unix(r.Int64(13), 0).UTC()
	return n
}

func decodeMemberRow(r sqlite.Row) model.Member {
	var proxyCIDRs []string
	_ = json.Unmarshal([]byte(r.String(7)), &proxyCIDRs)
	if proxyCIDRs == nil {
		proxyCIDRs = []string{}
	}
	lastSeen := time.Unix(r.Int64(19), 0).UTC()
	return model.Member{
		NetworkID:      r.String(0),
		NodeID:         r.String(1),
		Name:           r.String(2),
		Description:    r.String(3),
		Authorized:     r.Bool(4),
		Revoked:        r.Bool(5),
		AssignedIP:     r.String(6),
		ProxyCIDRs:     proxyCIDRs,
		EnableExitNode: r.Bool(8),
		Revision:       r.Int64(9),
		RuntimeStatus:  r.String(10),
		PeerCount:      int(r.Int64(11)),
		JoinedAt:       time.Unix(r.Int64(12), 0).UTC(),
		UpdatedAt:      time.Unix(r.Int64(13), 0).UTC(),
		Hostname:       r.String(14),
		OS:             r.String(15),
		Arch:           r.String(16),
		AppVersion:     r.String(17),
		LastIP:         r.String(18),
		LastSeenAt:     lastSeen,
		Online:         time.Since(lastSeen) <= onlineWindow,
	}
}

func normalizeFlags(f model.NetworkFlags) model.NetworkFlags {
	switch strings.ToLower(strings.TrimSpace(f.DefaultProtocol)) {
	case "tcp", "udp", "quic", "ws", "wss":
		f.DefaultProtocol = strings.ToLower(strings.TrimSpace(f.DefaultProtocol))
	default:
		f.DefaultProtocol = "tcp"
	}
	if f.MTU < 576 || f.MTU > 9000 {
		f.MTU = 1380
	}
	return f
}

func cleanStringSlice(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

func isValidPeerURI(uri string) bool {
	for _, prefix := range []string{"tcp://", "udp://", "ws://", "wss://", "quic://", "wg://", "ring://"} {
		if strings.HasPrefix(strings.ToLower(uri), prefix) && len(uri) > len(prefix) {
			return true
		}
	}
	return false
}

func isHexLen(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex {
			return false
		}
	}
	return true
}

func sanitizeShort(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 64 {
		return s[:64]
	}
	return s
}

func randomHex(numBytes int) (string, error) {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// hashPassword computes a salted iterated SHA-256 hash stored as "iter$salt$hex".
func hashPassword(password string) (string, error) {
	salt, err := randomHex(16)
	if err != nil {
		return "", err
	}
	sum := deriveHash(salt, password, 12000)
	return fmt.Sprintf("12000$%s$%s", salt, sum), nil
}

func verifyPassword(password, stored string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 3 {
		return false
	}
	var iter int
	if _, err := fmt.Sscanf(parts[0], "%d", &iter); err != nil || iter <= 0 {
		return false
	}
	computed := deriveHash(parts[1], password, iter)
	return subtle.ConstantTimeCompare([]byte(computed), []byte(parts[2])) == 1
}

func deriveHash(salt, password string, iter int) string {
	data := []byte(salt + ":" + password)
	var sum [32]byte
	for i := 0; i < iter; i++ {
		sum = sha256.Sum256(data)
		data = sum[:]
	}
	return hex.EncodeToString(sum[:])
}

func hashDeviceSecret(secret string) string {
	sum := sha256.Sum256([]byte("easyzt-device:" + strings.TrimSpace(secret)))
	return hex.EncodeToString(sum[:])
}

func verifySecretHash(secret, storedHash string) bool {
	computed := hashDeviceSecret(secret)
	return subtle.ConstantTimeCompare([]byte(computed), []byte(storedHash)) == 1
}
