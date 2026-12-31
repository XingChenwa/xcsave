package ps5

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	transferFileHeaderSize    = 1304
	transferFileHeaderMagic   = 0x35504647
	transferFileMaxSize       = 512 * 1024 * 1024
	transferRegistryMagic     = 0x35525547
	transferRegistryDescSize  = 24
	transferRegistryMaxSize   = 4096
	transferFileHeaderSizeOff = 240
	transferFilePathOff       = 276
	transferFilePathEnd       = 1300
	transferFileFinalFlagOff  = 274
)

// TransferSession owns the control and initialized data DT channels for one
// PS5 transfer session. Callers must call Close when finished.
type TransferSession struct {
	control *DTChannel
	data    *DTChannel
	close   sync.Once
}

type DownloadedFile struct {
	Path      string
	LocalName string
	LocalPath string
	Size      int64
	SHA256    string
	Header    []byte
	Image     bool
}

type EntryDownload struct {
	EntryID     int64
	Files       []DownloadedFile
	FinalHeader []byte
}

func resolveTransferConfig(cfg TransferConfig) (net.IP, TransferConfig, uint32, uint16, error) {
	host := net.ParseIP(strings.TrimSpace(cfg.Host))
	if host == nil || host.To4() == nil {
		return nil, TransferConfig{}, 0, 0, fmt.Errorf("PS5 地址无效")
	}
	host = host.To4()
	cfg.Host = host.String()
	cfg.HostID = strings.ToLower(strings.TrimSpace(cfg.HostID))
	if !hostIDPattern.MatchString(cfg.HostID) {
		return nil, TransferConfig{}, 0, 0, fmt.Errorf("PS5 身份无效")
	}
	cfg.Firmware = strings.ToLower(strings.TrimSpace(cfg.Firmware))
	if !firmwarePattern.MatchString(cfg.Firmware) {
		return nil, TransferConfig{}, 0, 0, fmt.Errorf("PS5 系统版本无效")
	}
	firmware, err := strconv.ParseUint(cfg.Firmware, 16, 32)
	if err != nil {
		return nil, TransferConfig{}, 0, 0, fmt.Errorf("PS5 系统版本无效")
	}
	protocol, err := ProtocolVersion(cfg.Firmware)
	if err != nil {
		return nil, TransferConfig{}, 0, 0, err
	}
	if cfg.ControlPort == 0 {
		cfg.ControlPort = transferControlPort
	}
	if cfg.DataPort == 0 {
		cfg.DataPort = transferDataPort
	}
	if cfg.DiscoveryPort == 0 {
		cfg.DiscoveryPort = defaultPairingDiscPort
	}
	for _, port := range []int{cfg.ControlPort, cfg.DataPort, cfg.DiscoveryPort} {
		if port < 1 || port > 65535 {
			return nil, TransferConfig{}, 0, 0, fmt.Errorf("传输端口无效")
		}
	}
	return host, cfg, uint32(firmware), protocol, nil
}

// OpenTransferSession wakes the PS5 transfer service, completes the power
// approval (when requested), connects the data channel and initializes it.
func OpenTransferSession(ctx context.Context, cfg TransferConfig, derive DeriveKeys, onStage TransferStage) (*TransferSession, error) {
	if derive == nil {
		return nil, fmt.Errorf("缺少存档服务密钥回调")
	}
	host, cfg, firmware, protocol, err := resolveTransferConfig(cfg)
	if err != nil {
		return nil, err
	}
	transferStage(onStage, TransferStageChecking, "正在唤醒 PS5 传输服务")
	if err := wakeTransferService(ctx, host, cfg.DiscoveryPort, cfg.Network); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("无法唤醒 PS5 传输服务：%v", err)
	}
	transferStage(onStage, TransferStageConnecting, "正在连接 PS5 控制通道")
	control, err := DialDTVersionWithNetwork(ctx, host.String(), cfg.ControlPort, derive, protocol, cfg.Network)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("无法连接 PS5 控制通道：%v", err)
	}
	closeOnError := true
	defer func() {
		if closeOnError {
			_ = control.Close()
		}
	}()
	power, err := transferPowerRequest(cfg, firmware)
	if err != nil {
		return nil, err
	}
	identity, err := control.Request(ctx, 0x91, power)
	if err != nil {
		return nil, fmt.Errorf("发送 PS5 身份请求失败：%v", err)
	}
	approved, err := control.Response(ctx, 0x91, identity)
	if err != nil {
		return nil, fmt.Errorf("读取 PS5 身份响应失败：%v", err)
	}
	if approved.Result == 33 {
		transferStage(onStage, TransferStageNeedPower, transferPowerMessage)
		approved, err = control.Response(ctx, 0x91, identity)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("等待 PS5 电源确认失败：%v", err)
		}
	}
	if approved.Result == 0x11 {
		return nil, fmt.Errorf("PS5 不再接受此配对，请重新配对")
	}
	if approved.Result != 0 {
		return nil, fmt.Errorf("PS5 拒绝了连接（0x%x）", approved.Result)
	}
	transferStage(onStage, TransferStageConnecting, "等待 PS5 准备存档通道")
	data, err := connectTransferData(ctx, host.String(), cfg.DataPort, derive, protocol, cfg.Network)
	if err != nil {
		return nil, err
	}
	if err := initializeTransferData(ctx, data); err != nil {
		_ = data.Close()
		return nil, err
	}
	closeOnError = false
	return &TransferSession{control: control, data: data}, nil
}

func connectTransferData(ctx context.Context, host string, port int, derive DeriveKeys, protocol uint16, profiles ...NetworkProfile) (*DTChannel, error) {
	profile := NetworkProfile{}
	if len(profiles) > 0 {
		profile = profiles[0]
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		conn, err := profile.dial(ctx, "tcp4", net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			timer := time.NewTimer(transferDataRetry)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
			continue
		}
		data, err := ConnectDT(ctx, conn, derive, protocol)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("无法连接 PS5 数据通道：%v", err)
		}
		return data, nil
	}
}

func initializeTransferData(ctx context.Context, data *DTChannel) error {
	initBody := make([]byte, 8)
	binary.LittleEndian.PutUint64(initBody, 11)
	initIdentity, err := data.Request(ctx, 0xa0, initBody)
	if err != nil {
		return fmt.Errorf("初始化数据通道失败：%v", err)
	}
	for {
		initResponse, err := data.Response(ctx, 0xa0, initIdentity)
		if err != nil {
			return fmt.Errorf("读取数据通道初始化响应失败：%v", err)
		}
		if initResponse.Result == 0 {
			return nil
		}
		if initResponse.Result != 0x23 {
			return fmt.Errorf("数据通道初始化被拒绝（0x%x）", initResponse.Result)
		}
		timer := time.NewTimer(transferInitWait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (s *TransferSession) Close() {
	s.close.Do(func() {
		if s.data != nil {
			_ = s.data.Close()
		}
		if s.control != nil {
			_ = s.control.Close()
		}
	})
}

func readTransferResult(ctx context.Context, channel *DTChannel, command byte, body []byte) (DTMessage, error) {
	identity, err := channel.Request(ctx, command, body)
	if err != nil {
		return DTMessage{}, err
	}
	response, err := channel.Response(ctx, command, identity)
	if err != nil {
		return DTMessage{}, err
	}
	if response.Result == 0x11 {
		return DTMessage{}, fmt.Errorf("PS5 不再接受此配对，请重新配对")
	}
	if response.Result != 0 {
		return DTMessage{}, fmt.Errorf("PS5 拒绝了 0x%x 请求（0x%x）", command, response.Result)
	}
	return response, nil
}

func (s *TransferSession) ReadMetadata(ctx context.Context) ([]byte, error) {
	body := make([]byte, 8)
	binary.LittleEndian.PutUint32(body[0:4], 1)
	binary.LittleEndian.PutUint32(body[4:8], 1)
	response, err := readTransferResult(ctx, s.data, 0xb2, body)
	if err != nil {
		return nil, fmt.Errorf("读取存档目录失败：%v", err)
	}
	if len(response.Body) < transferMetadataMin {
		return nil, fmt.Errorf("PS5 返回了无效的存档目录")
	}
	return response.Body, nil
}

// ReadRegistry reads the optional per-user registry blob. A declined registry
// read returns (nil, nil) so catalog downloads are not affected.
func (s *TransferSession) ReadRegistry(ctx context.Context, userID uint32) ([]byte, error) {
	body := make([]byte, 24)
	binary.LittleEndian.PutUint32(body[0:4], userID)
	binary.LittleEndian.PutUint32(body[4:8], 0x8c0)
	binary.LittleEndian.PutUint32(body[8:12], 1)
	binary.LittleEndian.PutUint32(body[12:16], 0)
	binary.LittleEndian.PutUint64(body[16:24], 3)
	identity, err := s.data.Request(ctx, 0xb5, body)
	if err != nil {
		return nil, err
	}
	response, err := s.data.Response(ctx, 0xb5, identity)
	if err != nil {
		return nil, err
	}
	// The console may decline the optional registry read. In that case it sends
	// no descriptor and the data stream stays aligned for the next request.
	if response.Result != 0 || len(response.Body) != 0 {
		return nil, nil
	}
	descriptor, err := s.data.Receive(ctx)
	if err != nil {
		return nil, fmt.Errorf("读取 PS5 注册表描述失败：%v", err)
	}
	if len(descriptor) != transferRegistryDescSize ||
		binary.LittleEndian.Uint32(descriptor[0:4]) != transferRegistryMagic ||
		binary.LittleEndian.Uint32(descriptor[4:8]) != userID {
		return nil, fmt.Errorf("PS5 注册表描述无效")
	}
	size := binary.LittleEndian.Uint64(descriptor[16:24])
	if size > transferRegistryMaxSize {
		return nil, fmt.Errorf("PS5 注册表过大")
	}
	return receiveTransferBody(ctx, s.data, size)
}

func receiveTransferBody(ctx context.Context, channel *DTChannel, size uint64) ([]byte, error) {
	if size > dtMaxBodySize {
		return nil, errDTInvalidRecord
	}
	body := make([]byte, 0, int(size))
	for uint64(len(body)) < size {
		part, err := channel.Receive(ctx)
		if err != nil {
			return nil, err
		}
		if len(part) == 0 || uint64(len(body))+uint64(len(part)) > size {
			return nil, errDTInvalidRecord
		}
		body = append(body, part...)
	}
	return body, nil
}

var transferUnsafeLeaf = regexp.MustCompile(`[\x00-\x1f<>:"/\\|?*]`)
var transferImageLeaf = regexp.MustCompile(`^sdimg_[A-Za-z0-9_.-]+$`)

func safeTransferLeaf(name string) string {
	clean := strings.ReplaceAll(name, `\`, "/")
	if idx := strings.LastIndex(clean, "/"); idx >= 0 {
		clean = clean[idx+1:]
	}
	clean = transferUnsafeLeaf.ReplaceAllString(clean, "_")
	clean = strings.TrimSpace(clean)
	if clean == "" || clean == "." || clean == ".." {
		return "save.dat"
	}
	if len(clean) > 120 {
		clean = clean[:120]
	}
	return clean
}

// DownloadEntry downloads every file of one catalogue entry. The caller owns
// targetDir and receives the local relative names plus SHA-256 hashes.
func (s *TransferSession) DownloadEntry(ctx context.Context, entryID int64, entryPath string, targetDir string, onProgress func(received, total int64)) (EntryDownload, error) {
	if s.data == nil {
		return EntryDownload{}, fmt.Errorf("数据通道未就绪")
	}
	if entryPath == "" {
		return EntryDownload{}, fmt.Errorf("存档路径为空")
	}
	if entryID < 0 || uint64(entryID) > uint64(^uint32(0)) {
		return EntryDownload{}, fmt.Errorf("存档条目无效")
	}
	if err := os.MkdirAll(targetDir, 0o700); err != nil {
		return EntryDownload{}, err
	}
	if err := requestTransferEntry(ctx, s.data, 2, entryID); err != nil {
		return EntryDownload{}, err
	}
	result := EntryDownload{EntryID: entryID}
	fileIndex := 0
	for {
		file, done, err := receiveTransferFileHeader(ctx, s.data, entryID, entryPath)
		if err != nil {
			return EntryDownload{}, err
		}
		if done {
			result.FinalHeader = file.Header
			break
		}
		remotePath := file.Path
		size := file.Size
		header := file.Header
		localName := fmt.Sprintf("%d-%d-%s", entryID, fileIndex, safeTransferLeaf(remotePath))
		localPath := filepath.Join(targetDir, localName)
		temporary := localPath + ".part"
		out, err := os.OpenFile(temporary, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			return EntryDownload{}, err
		}
		hash := sha256.New()
		var received int64
		writeErr := func() error {
			defer out.Close()
			for received < size {
				chunk, err := s.data.Receive(ctx)
				if err != nil {
					return err
				}
				if len(chunk) == 0 || int64(len(chunk)) > size-received {
					return errDTInvalidRecord
				}
				if _, err := out.Write(chunk); err != nil {
					return err
				}
				_, _ = hash.Write(chunk)
				received += int64(len(chunk))
				if onProgress != nil {
					onProgress(received, size)
				}
			}
			return nil
		}()
		if writeErr != nil {
			_ = os.Remove(temporary)
			return EntryDownload{}, fmt.Errorf("下载存档文件失败：%v", writeErr)
		}
		if err := os.Rename(temporary, localPath); err != nil {
			_ = os.Remove(temporary)
			return EntryDownload{}, err
		}
		result.Files = append(result.Files, DownloadedFile{
			Path:      remotePath,
			LocalName: localName,
			LocalPath: localPath,
			Size:      size,
			SHA256:    hex.EncodeToString(hash.Sum(nil)),
			Header:    append([]byte(nil), header...),
			Image:     transferImageLeaf.MatchString(safeTransferLeaf(remotePath)),
		})
		fileIndex++
	}
	return result, nil
}

// ListEntryHeaders reads one catalogue entry's file headers without receiving
// save bodies. Type 3 is the header-only form of the same 0xb2 request.
func (s *TransferSession) ListEntryHeaders(ctx context.Context, entryID int64, entryPath string) (EntryDownload, error) {
	if s.data == nil {
		return EntryDownload{}, fmt.Errorf("数据通道未就绪")
	}
	if entryPath == "" {
		return EntryDownload{}, fmt.Errorf("存档路径为空")
	}
	if entryID < 0 || uint64(entryID) > uint64(^uint32(0)) {
		return EntryDownload{}, fmt.Errorf("存档条目无效")
	}
	if err := requestTransferEntry(ctx, s.data, 3, entryID); err != nil {
		return EntryDownload{}, err
	}
	result := EntryDownload{EntryID: entryID}
	for {
		file, done, err := receiveTransferFileHeader(ctx, s.data, entryID, entryPath)
		if err != nil {
			return EntryDownload{}, err
		}
		if done {
			result.FinalHeader = file.Header
			break
		}
		result.Files = append(result.Files, DownloadedFile{
			Path:   file.Path,
			Size:   file.Size,
			Header: file.Header,
			Image:  transferImageLeaf.MatchString(safeTransferLeaf(file.Path)),
		})
	}
	return result, nil
}

func requestTransferEntry(ctx context.Context, channel *DTChannel, requestType uint32, entryID int64) error {
	body := make([]byte, 8)
	binary.LittleEndian.PutUint32(body[0:4], requestType)
	binary.LittleEndian.PutUint32(body[4:8], uint32(entryID))
	if _, err := readTransferResult(ctx, channel, 0xb2, body); err != nil {
		return fmt.Errorf("请求存档文件失败：%v", err)
	}
	return nil
}

type transferFileHeader struct {
	Header []byte
	Path   string
	Size   int64
}

func receiveTransferFileHeader(ctx context.Context, channel *DTChannel, entryID int64, entryPath string) (transferFileHeader, bool, error) {
	header, err := channel.Receive(ctx)
	if err != nil {
		return transferFileHeader{}, false, fmt.Errorf("读取存档文件头失败：%v", err)
	}
	if len(header) != transferFileHeaderSize ||
		binary.LittleEndian.Uint32(header[0:4]) != transferFileHeaderMagic ||
		binary.LittleEndian.Uint32(header[4:8]) != uint32(entryID) {
		return transferFileHeader{}, false, fmt.Errorf("PS5 存档文件头无效")
	}
	if header[transferFileFinalFlagOff] != 0 {
		return transferFileHeader{Header: append([]byte(nil), header...)}, true, nil
	}
	rawPath := header[transferFilePathOff:transferFilePathEnd]
	if end := bytes.IndexByte(rawPath, 0); end >= 0 {
		rawPath = rawPath[:end]
	}
	if !utf8.Valid(rawPath) {
		return transferFileHeader{}, false, fmt.Errorf("PS5 存档文件名无效")
	}
	remotePath := string(rawPath)
	if !strings.HasPrefix(remotePath, entryPath) ||
		strings.Contains(remotePath, "..") || strings.Contains(remotePath, "\\") {
		return transferFileHeader{}, false, fmt.Errorf("PS5 存档文件路径无效")
	}
	size := int64(binary.LittleEndian.Uint64(header[transferFileHeaderSizeOff : transferFileHeaderSizeOff+8]))
	if size < 0 || size > transferFileMaxSize {
		return transferFileHeader{}, false, fmt.Errorf("PS5 存档文件过大")
	}
	return transferFileHeader{Header: append([]byte(nil), header...), Path: remotePath, Size: size}, false, nil
}

// Finish asks the PS5 to close the transfer session with command 0x94. The
// caller should still Close the session afterwards. On real hardware this
// command can make the PS5 reboot, so it is only sent after a completed
// download, never after a catalogue-only read.
func (s *TransferSession) Finish(ctx context.Context) error {
	if s.control == nil {
		return nil
	}
	body := make([]byte, 8)
	if _, err := readTransferResult(ctx, s.control, 0x94, body); err != nil {
		return err
	}
	return nil
}
