//go:build !linux

package main

import (
	"errors"
	"time"
)

// serialExchange 仅在 Linux 上提供硬件访问。
func serialExchange(string, []byte, time.Duration, func([]byte) (bool, error)) error {
	return errors.New("串口访问需要 Linux")
}
