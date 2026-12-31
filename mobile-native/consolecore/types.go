// Package consolecore coordinates the existing PS5 protocol without a GUI,
// account token, HTTP client, WebView or Wails host. The native application
// supplies its own authenticated save-service transport through Service.
package consolecore

import (
	"context"
	"sync"
	"time"

	"xcsavebeta/ps5"
)

type Service interface{ Execute(string) string }

// LocalPorts configures only this application's listeners. Console's existing
// ports remain the remote PS5 endpoints and persist unchanged in backups.
type LocalPorts struct {
	LocalControlPort   int `json:"localControlPort,omitempty"`
	LocalDataPort      int `json:"localDataPort,omitempty"`
	LocalDiscoveryPort int `json:"localDiscoveryPort,omitempty"`
}

type Console struct {
	Host          string `json:"host"`
	HostID        string `json:"hostId"`
	Firmware      string `json:"firmware"`
	Name          string `json:"name"`
	ControlPort   int    `json:"controlPort,omitempty"`
	DataPort      int    `json:"dataPort,omitempty"`
	DiscoveryPort int    `json:"discoveryPort,omitempty"`
}
type User struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	AccountID string `json:"accountId,omitempty"`
}
type Entry struct {
	ID      int64  `json:"id"`
	Path    string `json:"path"`
	Owner   string `json:"owner"`
	TitleID string `json:"titleId"`
	Title   string `json:"title"`
	Size    int64  `json:"size"`
}
type Progress struct {
	BytesDone  int64  `json:"bytesDone"`
	BytesTotal int64  `json:"bytesTotal"`
	FilesDone  int    `json:"filesDone"`
	FilesTotal int    `json:"filesTotal"`
	Phase      string `json:"phase"`
}
type Backup struct {
	ID             string  `json:"id"`
	CreatedAt      int64   `json:"createdAt"`
	Console        Console `json:"console"`
	Owner          string  `json:"owner"`
	TitleID        string  `json:"titleId"`
	Title          string  `json:"title"`
	WorkspaceID    string  `json:"workspaceId"`
	WorkspacePath  string  `json:"workspacePath"`
	PackPath       string  `json:"packPath"`
	Images         int     `json:"images"`
	Files          int     `json:"files"`
	Bytes          int64   `json:"bytes"`
	PendingReceipt bool    `json:"pendingReceipt,omitempty"`
}
type ChangedImage struct {
	Index      int    `json:"index"`
	Name       string `json:"name"`
	BeforeSize int64  `json:"beforeSize"`
	Size       int64  `json:"size"`
}
type Preview struct {
	BackupID          string         `json:"backupId"`
	ConfirmationToken string         `json:"confirmationToken"`
	ExpiresAt         int64          `json:"expiresAt"`
	ChangedImages     []ChangedImage `json:"changedImages"`
	Files             int            `json:"files"`
	Bytes             int64          `json:"bytes"`
	Hash              string         `json:"hash"`
}
type Status struct {
	ps5.NetworkProfile
	LocalPorts
	OperationID          string                    `json:"operationId"`
	Busy                 bool                      `json:"busy"`
	State                string                    `json:"state"`
	Message              string                    `json:"message"`
	Error                string                    `json:"error,omitempty"`
	Consoles             []Console                 `json:"consoles"`
	Users                []User                    `json:"users"`
	Entries              []Entry                   `json:"entries"`
	Backups              []Backup                  `json:"backups"`
	WorkspacePath        string                    `json:"workspacePath,omitempty"`
	WorkspaceID          string                    `json:"workspaceId,omitempty"`
	Preview              *Preview                  `json:"preview,omitempty"`
	Progress             Progress                  `json:"progress"`
	ExportPath           string                    `json:"exportPath,omitempty"`
	ExportName           string                    `json:"exportName,omitempty"`
	DiscoveryDiagnostics *ps5.DiscoveryDiagnostics `json:"discoveryDiagnostics,omitempty"`
}
type fileRecord struct {
	EntryID    int64  `json:"entryId"`
	RemotePath string `json:"remotePath"`
	Local      string `json:"local"`
	Size       int64  `json:"size"`
	SHA256     string `json:"sha256"`
	Header     []byte `json:"header"`
	Image      bool   `json:"image"`
}
type imageRecord struct {
	Index         int    `json:"index"`
	Name          string `json:"name"`
	EntryID       int64  `json:"entryId"`
	FileLocal     string `json:"fileLocal"`
	OriginalHash  string `json:"originalHash"`
	OriginalSize  int64  `json:"originalSize"`
	WorkspaceHash string `json:"workspaceHash"`
	SFOSHA256     string `json:"sfoSha256"`
}
type reservation struct {
	SID      string `json:"sid"`
	Artifact string `json:"artifact"`
	Account  string `json:"account"`
}
type record struct {
	Backup       Backup            `json:"backup"`
	Entries      []Entry           `json:"entries"`
	Users        []User            `json:"users"`
	Files        []fileRecord      `json:"files"`
	Images       []imageRecord     `json:"images"`
	FinalHeaders map[int64][]byte  `json:"finalHeaders"`
	Registries   map[uint32][]byte `json:"registries"`
	MetadataHash string            `json:"metadataHash"`
	Reservation  *reservation      `json:"reservation,omitempty"`
	Confirmed    bool              `json:"confirmed,omitempty"`
	Abandoned    bool              `json:"abandoned,omitempty"`
}
type preparedPreview struct {
	Value     Preview
	Record    record
	PackPath  string
	PackHash  string
	Directory string
	Created   time.Time
}
type request struct {
	ps5.NetworkProfile
	LocalPorts
	Op        string `json:"op"`
	DataDir   string `json:"dataDir"`
	Target    string `json:"target"`
	TimeoutMS int    `json:"timeoutMs"`
	Console
	Owner             string  `json:"owner"`
	TitleID           string  `json:"titleId"`
	EntryIDs          []int64 `json:"entryIds"`
	BackupID          string  `json:"backupId"`
	ConfirmationToken string  `json:"confirmationToken"`
}
type coordinator struct {
	mu            sync.Mutex
	operations    sync.Mutex
	root          string
	localPorts    LocalPorts
	network       ps5.NetworkProfile
	service       Service
	status        Status
	cancel        context.CancelFunc
	workerID      string
	session       *ps5.TransferSession
	sessionCancel context.CancelFunc
	selected      Console
	metadata      string
	metadataHash  string
	previews      map[string]preparedPreview
}
