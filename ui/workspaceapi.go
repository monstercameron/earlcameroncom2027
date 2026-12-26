package ui

import "github.com/monstercameron/GoWebFrameWerks/rpc"

// Unified workspace RPCs: hub summary and owner security/API token management.
// Every procedure requires a live owner session (enforced on the server).
var (
	HubSummary       = rpc.Query[struct{}, HubSummaryOut](API, "hub.summary")
	AdminTokens      = rpc.Query[struct{}, []APITokenInfo](API, "admin.tokens")
	AdminCreateToken = rpc.Action[CreateTokenIn, CreatedTokenOut](API, "admin.createToken")
	AdminRevokeToken = rpc.Action[int64, struct{}](API, "admin.revokeToken")
	AdminSignIns     = rpc.Query[struct{}, []SignInOut](API, "admin.signIns")

	AdminDevices       = rpc.Query[struct{}, []DeviceOut](API, "admin.devices")
	AdminRevokeDevice  = rpc.Action[int64, struct{}](API, "admin.revokeDevice")
	AdminRevokeDevices = rpc.Action[struct{}, struct{}](API, "admin.revokeDevices")
	AdminSessions      = rpc.Query[struct{}, []SessionOut](API, "admin.sessions")
	AdminEndSession    = rpc.Action[string, struct{}](API, "admin.endSession")
	AdminEndSessions   = rpc.Action[struct{}, struct{}](API, "admin.endSessions") // all but the one that asks
)

// DeviceOut is a trusted device. It never holds the cookie or its hash.
type DeviceOut struct {
	ID         int64  `json:"id"`
	Browser    string `json:"browser"` // in words
	Agent      string `json:"agent"`   // what it calls itself
	CreatedAt  string `json:"createdAt"`
	LastUsedAt string `json:"lastUsedAt"`
	ExpiresAt  string `json:"expiresAt"`
	Current    bool   `json:"current"`
}

// SessionOut is one place where the owner is signed in.
type SessionOut struct {
	ID        string `json:"id"` // opens nothing
	Browser   string `json:"browser"`
	Agent     string `json:"agent"`
	CreatedAt string `json:"createdAt"`
	SeenAt    string `json:"seenAt"`
	Current   bool   `json:"current"`
}

// HubSummaryOut holds live workspace metrics displayed on /hub.
type HubSummaryOut struct {
	Published      int    `json:"published"`
	Draft          int    `json:"draft"`
	Scheduled      int    `json:"scheduled"`
	ActiveChats    int    `json:"activeChats"`
	ChatConfigured bool   `json:"chatConfigured"`
	ChatModel      string `json:"chatModel,omitempty"`
	ActiveTokens   int    `json:"activeTokens"`
	JobsTotal      int    `json:"jobsTotal"`
	JobsActive     int    `json:"jobsActive"`
	JobsOverdue    int    `json:"jobsOverdue"`
	JobsInterviews int    `json:"jobsInterviews"`
	WatchLocked    bool   `json:"watchLocked"`
	WatchRooms     int    `json:"watchRooms"`
	WatchViewers   int    `json:"watchViewers"`
	WatchMedia     int    `json:"watchMedia"`
}

// APITokenInfo is safe token metadata (never contains the secret or hash).
type APITokenInfo struct {
	ID         int64    `json:"id"`
	Name       string   `json:"name"`
	Prefix     string   `json:"prefix"`
	Scopes     []string `json:"scopes"`
	CreatedAt  string   `json:"createdAt"`
	LastUsedAt string   `json:"lastUsedAt,omitempty"`
	ExpiresAt  string   `json:"expiresAt,omitempty"`
}

// CreateTokenIn requests a new scoped API token with owner password confirmation.
type CreateTokenIn struct {
	Name     string   `json:"name"`
	Scopes   []string `json:"scopes"`
	TTLDays  int      `json:"ttlDays"` // 0 = never expires; 30, 90, 365
	Password string   `json:"password"`
}

// CreatedTokenOut returns the minted raw token once alongside its stored metadata.
type CreatedTokenOut struct {
	Token string       `json:"token"`
	Info  APITokenInfo `json:"info"`
}

// SignInOut is a single recent sign-in attempt row for /admin/security.
type SignInOut struct {
	Row   int    `json:"row"` // its place in the list: tries in one second are otherwise alike
	At    string `json:"at"`
	OK    bool   `json:"ok"`
	Agent string `json:"agent"`
}
