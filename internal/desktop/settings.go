package desktop

import (
	"errors"
	"path/filepath"
	"time"
)

var errSettingsConflict = errors.New("另一窗口已修改领取时间，已载入最新设置，请核对后重设")

type scheduleTime struct{ mode, start, end string }

func (s Settings) timing() scheduleTime {
	end := s.End
	if s.Mode == "fixed" {
		end = ""
	}
	return scheduleTime{s.Mode, s.Start, end}
}

// The time range is one choice: merging two independent endpoints could
// create a range that neither person selected. Switches are independent.
func applyEdits(base, edit, disk Settings) Settings {
	if edit.timing() != base.timing() {
		disk.Mode, disk.Start = edit.Mode, edit.Start
		if edit.Mode == "random" {
			disk.End = edit.End
		}
	}
	if edit.AutoBuyGifts != base.AutoBuyGifts {
		disk.AutoBuyGifts = edit.AutoBuyGifts
	}
	if edit.MonthTicket != base.MonthTicket {
		disk.MonthTicket = edit.MonthTicket
	}
	if edit.MailAttachments != base.MailAttachments {
		disk.MailAttachments = edit.MailAttachments
	}
	if edit.CatchUp != base.CatchUp {
		disk.CatchUp = edit.CatchUp
	}
	return disk
}

func (m Manager) save(base, edit Settings) (Settings, error) {
	gate, err := m.scheduleLock()
	if err != nil {
		return Settings{}, err
	}
	defer gate()
	unlock, err := m.acquire()
	if err != nil {
		return Settings{}, err
	}
	defer unlock()
	current, err := m.settings()
	if err != nil {
		return Settings{}, err
	}
	if base.timing() != edit.timing() && current.timing() != base.timing() && current.timing() != edit.timing() {
		return current, errSettingsConflict
	}
	next, err := replaceSettings(current, applyEdits(base, edit, current), time.Now())
	if err != nil {
		return current, err
	}
	if err := jsonSave(filepath.Join(m.Dir, "desktop-settings.json"), next); err != nil {
		return current, errors.New("设置未能写入，请检查本机存储和目录权限")
	}
	return next, nil
}
