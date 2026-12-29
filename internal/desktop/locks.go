package desktop

import (
	"errors"
	"fmt"
	"path/filepath"
)

var (
	errLockBusy  = errors.New("已有任务占用")
	errLockStore = errors.New("无法创建或打开锁文件，请检查本机存储和目录权限")
)

// Keep the file in place. Unlinking a lock would allow a second process to
// lock a different inode while the first one is still using the account.
func (m Manager) lock(name, action string) (func(), error) {
	unlock, err := lockFile(filepath.Join(m.Dir, name+".lck"))
	switch {
	case err == nil:
		return unlock, nil
	case errors.Is(err, errLockBusy):
		return nil, fmt.Errorf("%s%w，请稍后再试", action, errLockBusy)
	default:
		return nil, fmt.Errorf("%s%w", action, errLockStore)
	}
}

func (m Manager) acquire() (func(), error) {
	return m.lock("claim", "账户操作")
}

func (m Manager) scheduleLock() (func(), error) {
	return m.lock("schedule-config", "定时设置")
}
