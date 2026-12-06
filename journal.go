package main

import (
	"log"
	"sync"
	"time"
)

const journalLimit = 300

type Event struct {
	Time    time.Time `json:"time"`
	Level   string    `json:"level"`
	Message string    `json:"message"`
}

type Journal struct {
	mu          sync.RWMutex
	events      [journalLimit]Event
	next, count int
}

// add 记录服务事件，内存最多保留最近 300 条。
func (j *Journal) add(level, message string) {
	j.mu.Lock()
	j.events[j.next] = Event{time.Now(), level, message}
	j.next = (j.next + 1) % journalLimit
	j.count = min(j.count+1, journalLimit)
	j.mu.Unlock()
	log.Printf("[%s] %s", level, message)
}

func (j *Journal) recent() []Event {
	j.mu.RLock()
	defer j.mu.RUnlock()
	result := make([]Event, j.count)
	for i := range result {
		result[i] = j.events[(j.next+journalLimit-1-i)%journalLimit]
	}
	return result
}

// logChanges 记录状态变更，避免每轮正常巡检产生重复日志。
func (m *Manager) logChanges(previous, current Snapshot) {
	if previous.Device == nil && current.Device != nil {
		m.journal.add("info", "发现模组 "+current.Device.ID+"，AT 端口 "+current.Device.Port)
	} else if previous.Device != nil && current.Device == nil {
		m.journal.add("warn", "模组离线或已取消选择")
	} else if previous.Device != nil && current.Device != nil && *previous.Device != *current.Device {
		m.journal.add("info", "模组接口变更为 "+current.Device.ID+" / "+current.Device.Port)
	}
	if current.Active != nil && (previous.Active == nil || *current.Active != *previous.Active) {
		if *current.Active {
			m.journal.add("info", "PDP 已激活")
		} else {
			m.journal.add("warn", "PDP 未激活")
		}
	}
	if current.Message != previous.Message && current.Message != "巡检完成" {
		m.journal.add("warn", current.Message)
	}
}
