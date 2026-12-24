package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mostlygeek/llama-swap/internal/config"
)

func TestServer_ComfyQueue(t *testing.T) {
	var cancelled string
	comfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			body, _ := io.ReadAll(r.Body)
			cancelled = r.URL.Path + " " + string(body)
			return
		}
		io.WriteString(w, `{"queue_running":[[1,"a",{"9":{"class_type":"SaveVideo"},"8":{"class_type":"SaveImage"}}]],
			"queue_pending":[[3,"c",{}],[2,"b",{"4":{"class_type":"SaveImage"}}]]}`)
	}))
	defer comfy.Close()
	s := &Server{cfg: config.Config{Models: map[string]config.ModelConfig{config.ComfyUIModelID: {Proxy: comfy.URL}}}}

	q := s.readComfyQueue(context.Background())
	var got []string
	for _, j := range q.Jobs {
		got = append(got, j.ID+":"+j.State+":"+j.Kind)
	}
	if want := "a:running:video b:queued:image c:queued:job"; strings.Join(got, " ") != want {
		t.Fatalf("jobs = %q, want %q", strings.Join(got, " "), want)
	}

	for id, want := range map[string]string{
		"a": `/interrupt {"prompt_id":"a"}`,
		"b": `/queue {"delete":["b"]}`,
	} {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r.SetPathValue("id", id)
		s.handleAPIComfyCancel(httptest.NewRecorder(), r)
		if cancelled != want {
			t.Errorf("cancel %s sent %q, want %q", id, cancelled, want)
		}
	}
}
