//go:build darwin

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
)

const macBundleIdentifier = "io.yhzhu99.agent-voice-notify"

func currentAppBundlePath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	if idx := strings.Index(exe, ".app/"); idx >= 0 {
		return exe[:idx+4]
	}
	return ""
}

// parseBTMLoginStatus inspects `sfltool dumpbtm` output to determine whether
// macOS Login Items already has an enabled entry for this app bundle, either
// under the current bundle identifier or a legacy identifier at the same path.
func parseBTMLoginStatus(dump, bundlePath, bundleID string) (sameBundleEnabled, otherBundleEnabled bool) {
	cleanPath := filepath.Clean(strings.TrimSpace(bundlePath))
	if cleanPath == "." {
		cleanPath = ""
	}

	type btmItem struct {
		typ        string
		disp       string
		url        string
		bundleID   string
		identifier string
	}
	var cur *btmItem
	flush := func() {
		if cur == nil {
			return
		}
		isApp := strings.Contains(strings.ToLower(cur.typ), "app (0x2)") || strings.Contains(strings.ToLower(cur.typ), "login item")
		isEnabled := strings.Contains(strings.ToLower(cur.disp), "enabled") && !strings.Contains(strings.ToLower(cur.disp), "disabled")
		if !isApp || !isEnabled {
			cur = nil
			return
		}
		itemURL := strings.TrimPrefix(strings.TrimSpace(cur.url), "file://")
		itemURL = strings.TrimRight(itemURL, "/")
		sameID := bundleID != "" && (cur.bundleID == bundleID || cur.identifier == "2."+bundleID)
		samePath := cleanPath != "" && itemURL != "" && filepath.Clean(itemURL) == cleanPath
		if sameID {
			sameBundleEnabled = true
		} else if samePath {
			otherBundleEnabled = true
		}
		cur = nil
	}

	for _, rawLine := range strings.Split(dump, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if strings.HasPrefix(trimmed, "#") && strings.HasSuffix(trimmed, ":") {
			flush()
			cur = &btmItem{}
			continue
		}
		if cur == nil {
			continue
		}
		k, v, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		switch k {
		case "Type":
			cur.typ = v
		case "Disposition":
			cur.disp = v
		case "URL":
			cur.url = v
		case "Bundle Identifier":
			cur.bundleID = v
		case "Identifier":
			cur.identifier = v
		}
	}
	flush()
	return sameBundleEnabled, otherBundleEnabled
}

func btmLoginState() (sameBundleEnabled, otherBundleEnabled bool) {
	out, err := exec.Command("sfltool", "dumpbtm").Output()
	if err != nil {
		return false, false
	}
	return parseBTMLoginStatus(string(out), currentAppBundlePath(), macBundleIdentifier)
}

func queryOpenAtLogin() bool {
	if mygo.App.OpenAtLogin() {
		return true
	}
	same, other := btmLoginState()
	return same || other
}

func applyOpenAtLogin(on bool) error {
	if on {
		if mygo.App.OpenAtLogin() {
			return nil
		}
		// Never double-register via SMAppService if System Settings / BTM already
		// holds an active Login Item for this app bundle.
		if same, other := btmLoginState(); same || other {
			return nil
		}
		return mygo.App.SetOpenAtLogin(true)
	}

	if mygo.App.OpenAtLogin() {
		if err := mygo.App.SetOpenAtLogin(false); err != nil {
			return err
		}
	}
	if same, other := btmLoginState(); same || other {
		return errors.New("请在「系统设置 › 登录项」中手动移除已有条目")
	}
	return nil
}
