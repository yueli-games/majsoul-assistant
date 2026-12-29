package desktop

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

var (
	errLoginSave   = errors.New("登录资料未保存，请检查本机存储和目录权限")
	errLoginStored = errors.New("已保存新登录，但未能确认账户摘要，请先刷新核对")
	errHistoryRead = errors.New("无法读取运行记录，请检查本机存储和目录权限")
	errHistorySave = errors.New("运行记录未能保存，请在游戏内核对结果，勿重复执行")
)

// Write, sync and close a private file before publishing its name. Callers
// can stage both halves of an account change before disturbing either one.
func stageFile(path string, b []byte) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".majsoul-*")
	if err != nil {
		return "", err
	}
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func atomic(path string, b []byte) error {
	tmp, err := stageFile(path, b)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	return os.Rename(tmp, path)
}

func regularOrMissing(path string) bool {
	f, err := os.Lstat(path)
	return errors.Is(err, os.ErrNotExist) || err == nil && f.Mode().IsRegular()
}

// Requires the account lock. Retire the previous view before switching
// identity. Even a crash between renames must never attach it to a new login.
func (m Manager) storeLogin(record []byte, v AccountView) (os.FileInfo, error) {
	login := filepath.Join(m.Dir, "desktop-login")
	view := filepath.Join(m.Dir, "desktop-account-view.json")
	if !regularOrMissing(login) {
		return nil, errLoginSave
	}
	if !regularOrMissing(view) {
		return nil, errViewSave
	}
	body, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, errViewSave
	}
	summary, err := stageFile(view, body)
	if err != nil {
		return nil, errViewSave
	}
	defer os.Remove(summary)
	save, err := stageFile(login, record)
	if err != nil {
		return nil, errLoginSave
	}
	defer os.Remove(save)
	if err = os.Remove(view); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, errViewSave
	}
	if err = os.Rename(save, login); err != nil {
		return nil, errLoginSave
	}
	identity, err := os.Stat(login)
	if err != nil || os.Rename(summary, view) != nil {
		return nil, errLoginStored
	}
	return identity, nil
}

// Record the remote outcome even if reading or acquiring the account failed.
// Failure to append history is a separate local problem, never a retry signal.
func (m Manager) recordRun(prefix, result string, runErr error) error {
	if runErr != nil {
		if result != "" {
			result += " · "
		}
		result += runErr.Error()
	}
	if result != "" {
		if err := m.log(prefix+result, runErr == nil); err != nil {
			return errors.Join(runErr, errHistorySave)
		}
	}
	return runErr
}
