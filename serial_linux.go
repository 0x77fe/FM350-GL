package main

import (
	"errors"
	"fmt"
	"syscall"
	"time"
	"unsafe"
)

// serialExchange 配置 USB 串口为原始模式，读写均受同一截止时间约束。
func serialExchange(port string, payload []byte, timeout time.Duration, consume func([]byte) (bool, error)) error {
	fd, err := syscall.Open(port, syscall.O_RDWR|syscall.O_NOCTTY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	var term syscall.Termios
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), syscall.TCGETS, uintptr(unsafe.Pointer(&term))); errno != 0 {
		return errno
	}
	term.Iflag, term.Oflag, term.Lflag = 0, 0, 0
	term.Cflag = syscall.B115200 | syscall.CS8 | syscall.CREAD | syscall.CLOCAL
	term.Cc[syscall.VMIN], term.Cc[syscall.VTIME] = 0, 0
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), syscall.TCSETS, uintptr(unsafe.Pointer(&term))); errno != 0 {
		return errno
	}
	const tcflush = 0x540B
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), tcflush, 0); errno != 0 {
		return errno
	}

	deadline := time.Now().Add(timeout)
	for len(payload) != 0 && time.Now().Before(deadline) {
		n, err := syscall.Write(fd, payload)
		if n > 0 {
			payload = payload[n:]
		}
		if err != nil && !errors.Is(err, syscall.EAGAIN) && !errors.Is(err, syscall.EINTR) {
			return err
		}
		if len(payload) != 0 {
			time.Sleep(15 * time.Millisecond)
		}
	}

	buffer := make([]byte, 4096)
	for time.Now().Before(deadline) {
		n, err := syscall.Read(fd, buffer)
		if err != nil && !errors.Is(err, syscall.EAGAIN) && !errors.Is(err, syscall.EINTR) {
			return err
		}
		if n > 0 {
			done, err := consume(buffer[:n])
			if done || err != nil {
				return err
			}
		} else {
			time.Sleep(15 * time.Millisecond)
		}
	}
	return fmt.Errorf("响应超时")
}
