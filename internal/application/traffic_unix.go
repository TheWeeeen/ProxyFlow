//go:build !windows

package application

import (
	"errors"
	"os"
)

func CheckTrafficPermission() error {
	if os.Geteuid() != 0 {
		return errors.New("для TUN запустите ProxyFlow с правами root")
	}
	return nil
}
