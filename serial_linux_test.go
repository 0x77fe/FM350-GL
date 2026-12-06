package main

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// TestSerialExchange 在 Linux 伪终端验证字节读写、回显过滤和最终结果。
func TestSerialExchange(t *testing.T) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	var unlock, number uint32
	for _, ioctl := range []struct{ request, data uintptr }{
		{syscall.TIOCSPTLCK, uintptr(unsafe.Pointer(&unlock))},
		{syscall.TIOCGPTN, uintptr(unsafe.Pointer(&number))},
	} {
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), ioctl.request, ioctl.data); errno != 0 {
			t.Fatal(errno)
		}
	}
	port := fmt.Sprintf("/dev/pts/%d", number)
	slave, err := os.OpenFile(port, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer slave.Close()
	responder := make(chan error, 1)
	go func() {
		buffer := make([]byte, 64)
		var request string
		for !strings.Contains(request, "\r") {
			n, err := master.Read(buffer)
			if err != nil {
				responder <- err
				return
			}
			request += string(buffer[:n])
		}
		if request != "AT+CGMM\r" {
			responder <- fmt.Errorf("串口请求为 %q", request)
			return
		}
		_, err := master.Write([]byte("AT+CGMM\r\nFM350-GL\r\nOK\r\n"))
		responder <- err
	}()
	result, err := exchangeAT(port, "AT+CGMM", time.Second)
	if err != nil || result.Result != "OK" || len(result.Lines) != 1 || result.Lines[0] != "FM350-GL" {
		t.Fatalf("串口响应异常：%+v %v", result, err)
	}
	if err := <-responder; err != nil {
		t.Fatal(err)
	}
}
