package application

import (
	"errors"
	"golang.org/x/sys/windows"
)

func CheckTrafficPermission() error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("для TUN перезапустите ProxyFlow от имени администратора")
	}
	return nil
}
