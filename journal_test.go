package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestJournalLimitAndRPCView(t *testing.T) {
	sink := log.Writer()
	log.SetOutput(io.Discard)
	defer log.SetOutput(sink)
	m := newManager(&fakeModem{}, defaults)
	for i := 0; i < journalLimit+2; i++ {
		m.journal.add("info", fmt.Sprint(i))
	}
	api := &API{manager: m, saveConfig: func(Config) error { return nil }, applyNetwork: func(Config) error { return nil }}
	w := httptest.NewRecorder()
	api.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/logs", nil))
	var result struct{ Events []Event }
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || len(result.Events) != journalLimit || result.Events[0].Message != "301" ||
		result.Events[journalLimit-1].Message != "2" {
		t.Fatalf("日志长度或顺序有误：%d，%d 条", w.Code, len(result.Events))
	}
	w = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/config", strings.NewReader(`{"apn":"cmnet"}`))
	req.Header.Set("Content-Type", "application/json")
	api.ServeHTTP(w, req)
	if w.Code != 200 || m.config.APN != "cmnet" || m.journal.recent()[0].Message != "拨号配置已保存，自动拨号=false" {
		t.Fatal(w.Body.String())
	}
}
