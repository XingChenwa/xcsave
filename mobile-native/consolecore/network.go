package consolecore

import (
	"errors"

	"xcsavebeta/ps5"
)

// setNetwork updates only the next PS5 operation's native network snapshot.
// An identical refresh must not reset a user's still-open catalogue session.
func (c *coordinator) setNetwork(value ps5.NetworkProfile) (Status, error) {
	profile, err := ps5.NormalizeNetwork(value)
	if err != nil {
		return c.snapshot(), err
	}
	c.mu.Lock()
	if c.network.Equal(profile) {
		c.mu.Unlock()
		return c.snapshot(), nil
	}
	if c.status.Busy || c.workerID != "" {
		c.mu.Unlock()
		return c.snapshot(), errors.New("主机任务运行中，不能切换网络；请先取消并等待任务结束")
	}
	session, cancelSession, cancel := c.session, c.sessionCancel, c.cancel
	c.session = nil
	c.sessionCancel = nil
	c.cancel = nil
	c.metadata = ""
	c.metadataHash = ""
	c.network = profile.Snapshot()
	c.status.NetworkProfile = profile.Snapshot()
	c.status.Consoles = []Console{}
	c.status.Users = []User{}
	c.status.Entries = []Entry{}
	c.status.Error = ""
	c.status.State = "network_changed"
	c.status.Message = "主机网络已更新，请重新发现并读取主机目录"
	c.previews = map[string]preparedPreview{}
	c.status.Preview = nil
	c.status.DiscoveryDiagnostics = nil
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if cancelSession != nil {
		cancelSession()
	}
	if session != nil {
		session.Close()
	}
	return c.snapshot(), nil
}
