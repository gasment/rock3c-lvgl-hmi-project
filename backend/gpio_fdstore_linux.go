//go:build linux

package main

import (
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

type gpioFDStore struct {
	notify    func(string, ...int) error
	held      map[int]bool
	inherited map[int]gpioPort
}

func newGPIOFDStore() *gpioFDStore {
	socket := os.Getenv("NOTIFY_SOCKET")
	if socket == "" {
		return nil
	}
	store := &gpioFDStore{
		notify: func(message string, fds ...int) error {
			return notifyGPIOFDStore(socket, message, fds)
		},
		held: make(map[int]bool), inherited: make(map[int]gpioPort),
	}
	if os.Getenv("LISTEN_PID") != strconv.Itoa(os.Getpid()) {
		return store
	}
	count, err := strconv.Atoi(os.Getenv("LISTEN_FDS"))
	names := strings.Split(os.Getenv("LISTEN_FDNAMES"), ":")
	for _, key := range []string{"LISTEN_PID", "LISTEN_FDS", "LISTEN_FDNAMES"} {
		_ = os.Unsetenv(key)
	}
	if err != nil || count < 0 || count > maxGPIO+1 || count != len(names) {
		log.Printf("systemd 传入的 GPIO 文件描述符清单无效")
		return store
	}
	for index, name := range names {
		fd := 3 + index
		unix.CloseOnExec(fd)
		number, err := strconv.Atoi(strings.TrimPrefix(name, gpioFDStorePrefix))
		if err != nil || number < 0 || number > maxGPIO || name != gpioFDStorePrefix+strconv.Itoa(number) || store.held[number] {
			_ = unix.Close(fd)
			continue
		}
		store.inherited[number] = kernelGPIO(fd)
		store.held[number] = true
	}
	return store
}

func (s *gpioFDStore) discardUnused(specs []gpioSpec) {
	wanted := make(map[int]bool)
	for _, spec := range specs {
		if spec.output && spec.Restore {
			wanted[spec.GPIO] = true
		}
	}
	for number, port := range s.inherited {
		if wanted[number] {
			continue
		}
		if err := s.remove(number); err != nil {
			log.Print(err)
		}
		port.close()
		delete(s.inherited, number)
	}
}

func (s *gpioFDStore) take(number int) gpioPort {
	if s == nil {
		return nil
	}
	port := s.inherited[number]
	delete(s.inherited, number)
	return port
}

func (s *gpioFDStore) remove(number int) error {
	if s == nil || !s.held[number] {
		return nil
	}
	if err := s.notify("FDSTOREREMOVE=1\nFDNAME=" + gpioFDStorePrefix + strconv.Itoa(number)); err != nil {
		return fmt.Errorf("systemd 释放 GPIO %d 保持失败：%w", number, err)
	}
	delete(s.held, number)
	return nil
}

func (s *gpioFDStore) sync(lines []*gpioLine) {
	if s == nil {
		return
	}
	wanted := make(map[int]*gpioLine)
	for _, line := range lines {
		if line.output && line.Restore && line.port != nil {
			wanted[line.GPIO] = line
		}
	}
	for number := range s.held {
		if wanted[number] == nil {
			if err := s.remove(number); err != nil {
				log.Print(err)
			}
		}
	}
	for number, line := range wanted {
		fd, ok := line.port.(kernelGPIO)
		if !ok || s.held[number] {
			continue
		}
		if err := s.notify("FDSTORE=1\nFDPOLL=0\nFDNAME="+gpioFDStorePrefix+strconv.Itoa(number), int(fd)); err != nil {
			log.Printf("systemd 保持 GPIO %d 失败：%v", number, err)
			continue
		}
		s.held[number] = true
	}
}

func notifyGPIOFDStore(socket, message string, fds []int) error {
	fd, err := unix.Socket(unix.AF_UNIX, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	address := &unix.SockaddrUnix{Name: socket}
	send := func(message string, fds []int) error {
		var rights []byte
		if len(fds) != 0 {
			rights = unix.UnixRights(fds...)
		}
		return unix.Sendmsg(fd, []byte(message), rights, address, unix.MSG_NOSIGNAL)
	}

	var barrier [2]int
	if err := unix.Pipe2(barrier[:], unix.O_CLOEXEC); err != nil {
		return err
	}
	defer unix.Close(barrier[0])
	if err := send(message, fds); err != nil {
		unix.Close(barrier[1])
		return err
	}
	err = send("BARRIER=1", barrier[1:])
	unix.Close(barrier[1])
	if err != nil {
		return err
	}

	// The manager closes its copy after processing the earlier notification.
	events := []unix.PollFd{{Fd: int32(barrier[0])}}
	n, err := unix.Poll(events, 1000)
	if err != nil {
		return err
	}
	if n == 0 || events[0].Revents&unix.POLLHUP == 0 {
		return fmt.Errorf("等待 systemd 处理 GPIO 文件描述符超时")
	}
	return nil
}
