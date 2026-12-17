//go:build !darwin

package main

import "github.com/egoist/mygo"

func queryOpenAtLogin() bool {
	return mygo.App.OpenAtLogin()
}

func applyOpenAtLogin(on bool) error {
	if mygo.App.OpenAtLogin() == on {
		return nil
	}
	return mygo.App.SetOpenAtLogin(on)
}
