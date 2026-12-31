package ps5mock

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// Service substitutes only the native callback during tests. Its "opaque"
// files have an explicit test marker and are ZIP wrappers, never encrypted
// game saves. It does not call a provider or implement a protected algorithm.
type Service struct {
	Root                                                  string
	Host                                                  *Host
	mu                                                    sync.Mutex
	ReserveCalls, ReceiptCalls, ReleaseCalls, CancelCalls int
	FailReceipt                                           int
	ReceiptBeforeAck                                      bool
	BlockEncrypt                                          bool
	EncryptEntered                                        chan struct{}
	encryptStarted                                        sync.Once
	blocked                                               map[string]chan struct{}
}

func NewService(root string, host *Host) *Service {
	return &Service{Root: root, Host: host, EncryptEntered: make(chan struct{}), blocked: map[string]chan struct{}{}}
}

func (service *Service) Execute(payload string) string {
	var q map[string]any
	if json.Unmarshal([]byte(payload), &q) != nil {
		return serviceReply(nil, errors.New("malformed native callback"))
	}
	result, err := service.execute(q)
	return serviceReply(result, err)
}
func serviceReply(data any, err error) string {
	v := map[string]any{"ok": err == nil, "status": 200}
	if err == nil {
		v["data"] = data
	} else {
		v["status"] = 503
		v["error"] = err.Error()
	}
	raw, _ := json.Marshal(v)
	return string(raw)
}

func (service *Service) execute(q map[string]any) (any, error) {
	op, _ := q["op"].(string)
	id, _ := q["operationId"].(string)
	if id == "" {
		return nil, errors.New("missing operation identity")
	}
	switch op {
	case "console.service.identity":
		return map[string]any{"signedIn": true, "account": "fixture-user"}, nil
	case "console.service.derive":
		service.mu.Lock()
		returning := service.ReserveCalls > 0
		service.mu.Unlock()
		if returning && q["sid"] != strings.Repeat("a", 32) {
			return nil, errors.New("return DT callback lost the active reservation session")
		}
		for _, key := range []string{"clientValue", "serverValue"} {
			raw, _ := q[key].(string)
			data, err := hex.DecodeString(raw)
			if err != nil || len(data) != 16 {
				return nil, errors.New("derive must receive exactly the existing 16-byte values")
			}
		}
		keys, _ := FixedKeys(context.Background(), nil, nil)
		return map[string]any{"keys": hex.EncodeToString(keys)}, nil
	case "console.service.cancel":
		service.mu.Lock()
		service.CancelCalls++
		if signal := service.blocked[id]; signal != nil {
			close(signal)
			delete(service.blocked, id)
		}
		service.mu.Unlock()
		return map[string]any{"cancelled": true}, nil
	case "console.service.reserve":
		digest := regexp.MustCompile(`^[0-9a-f]{64}$`)
		for _, key := range []string{"device", "account", "batch"} {
			value, _ := q[key].(string)
			if !digest.MatchString(value) {
				return nil, fmt.Errorf("reserve %s must be a digest", key)
			}
		}
		files, ok := q["files"].([]any)
		if !ok || len(files) != 1 {
			return nil, errors.New("test reservation did not preserve one selected image")
		}
		file, ok := files[0].(map[string]any)
		if !ok || file["name"] != service.Host.Fixture.Leaf {
			return nil, errors.New("reservation image identity mismatch")
		}
		service.mu.Lock()
		service.ReserveCalls++
		service.mu.Unlock()
		return map[string]any{"sid": strings.Repeat("a", 32), "artifact": "test-artifact", "account": "fixture-user"}, nil
	case "console.service.receipt":
		service.mu.Lock()
		service.ReceiptCalls++
		if !service.Host.WasAcknowledged() {
			service.ReceiptBeforeAck = true
		}
		fail := service.FailReceipt > 0
		if fail {
			service.FailReceipt--
		}
		service.mu.Unlock()
		if fail {
			return nil, errors.New("injected receipt outage")
		}
		return map[string]any{"state": "sealed"}, nil
	case "console.service.release":
		service.mu.Lock()
		service.ReleaseCalls++
		service.mu.Unlock()
		return map[string]any{"state": "released"}, nil
	case "console.service.decrypt", "console.service.encrypt":
		input, _ := q["inputPath"].(string)
		output, _ := q["outputPath"].(string)
		if err := service.checkPaths(input, output); err != nil {
			return nil, err
		}
		data, err := os.ReadFile(input)
		if err != nil {
			return nil, err
		}
		if op == "console.service.decrypt" {
			data, err = unwrapOpaque(data)
		} else {
			if q["accountId"] != service.Host.Fixture.AccountID || q["sid"] != strings.Repeat("a", 32) {
				return nil, errors.New("encrypt lost account or reservation")
			}
			service.mu.Lock()
			block := service.BlockEncrypt
			signal := make(chan struct{})
			if block {
				service.blocked[id] = signal
			}
			service.mu.Unlock()
			if block {
				service.encryptStarted.Do(func() { close(service.EncryptEntered) })
				<-signal
				return nil, errors.New("test native callback cancelled")
			}
			data, err = zipMembers("", map[string][]byte{service.Host.Fixture.Leaf: append([]byte(opaqueMarker), data...)})
		}
		if err != nil {
			return nil, err
		}
		if err = os.WriteFile(output, data, 0600); err != nil {
			return nil, err
		}
		return map[string]any{"path": output}, nil
	default:
		return nil, fmt.Errorf("unexpected callback: %s", op)
	}
}

func (service *Service) checkPaths(input, output string) error {
	root, err := filepath.EvalSymlinks(service.Root)
	if err != nil {
		return err
	}
	for _, path := range []string{input, filepath.Dir(output)} {
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, real)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return errors.New("callback path escaped native-granted private root")
		}
	}
	if _, err := os.Lstat(output); !os.IsNotExist(err) {
		return errors.New("native callback refused overwrite")
	}
	return nil
}

func (service *Service) Counts() (reserve, receipt, release, cancel int, early bool) {
	service.mu.Lock()
	defer service.mu.Unlock()
	return service.ReserveCalls, service.ReceiptCalls, service.ReleaseCalls, service.CancelCalls, service.ReceiptBeforeAck
}
