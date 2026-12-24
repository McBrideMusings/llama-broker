package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/mostlygeek/llama-swap/internal/config"
	"github.com/mostlygeek/llama-swap/internal/swaputil"
)

// ComfyUI keeps its own job queue, which the broker's queue knows nothing
// about. These handlers ask ComfyUI directly, never through the broker, so
// looking at the queue does not start it.

const comfyTimeout = 3 * time.Second

type comfyJob struct {
	ID    string `json:"id"`
	State string `json:"state"` // "running" or "queued"
	Kind  string `json:"kind"`  // "image", "video", "audio", "3d" or "job"
}

type comfyQueue struct {
	Configured bool       `json:"configured"`
	Reachable  bool       `json:"reachable"`
	Jobs       []comfyJob `json:"jobs"`
}

func (s *Server) comfyURL() string {
	return strings.TrimRight(s.cfg.Models[config.ComfyUIModelID].Proxy, "/")
}

func (s *Server) readComfyQueue(ctx context.Context) comfyQueue {
	q := comfyQueue{Jobs: []comfyJob{}}
	base := s.comfyURL()
	if base == "" {
		return q
	}
	q.Configured = true

	var body struct {
		Running [][]json.RawMessage `json:"queue_running"`
		Pending [][]json.RawMessage `json:"queue_pending"`
	}
	ctx, cancel := context.WithTimeout(ctx, comfyTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/queue", nil)
	if err != nil {
		return q
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return q
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&body) != nil {
		return q
	}
	q.Reachable = true

	add := func(state string, entries [][]json.RawMessage) {
		// Each entry is [number, prompt_id, prompt, ...]; lower numbers run first.
		slices.SortFunc(entries, func(a, b []json.RawMessage) int { return int(comfyNumber(a) - comfyNumber(b)) })
		for _, e := range entries {
			var id string
			if len(e) < 2 || json.Unmarshal(e[1], &id) != nil {
				continue
			}
			job := comfyJob{ID: id, State: state, Kind: "job"}
			if len(e) > 2 {
				job.Kind = comfyKind(e[2])
			}
			q.Jobs = append(q.Jobs, job)
		}
	}
	add(swaputil.PhaseRunning, body.Running)
	add(swaputil.PhaseQueued, body.Pending)
	return q
}

func comfyNumber(entry []json.RawMessage) float64 {
	var n float64
	if len(entry) > 0 {
		_ = json.Unmarshal(entry[0], &n)
	}
	return n
}

// comfyKind names what a prompt makes, from the classes of its save nodes.
func comfyKind(prompt json.RawMessage) string {
	var nodes map[string]struct {
		Class string `json:"class_type"`
	}
	if json.Unmarshal(prompt, &nodes) != nil {
		return "job"
	}
	var saves []string
	for _, n := range nodes {
		c := strings.ToLower(n.Class)
		if strings.Contains(c, "save") || strings.Contains(c, "combine") {
			saves = append(saves, c)
		}
	}
	all := strings.Join(saves, " ")
	// A video workflow often saves stills too, so the rarer outputs win.
	for _, k := range []struct{ word, kind string }{
		{"video", "video"}, {"webm", "video"}, {"glb", "3d"}, {"mesh", "3d"}, {"audio", "audio"}, {"image", "image"},
	} {
		if strings.Contains(all, k.word) {
			return k.kind
		}
	}
	return "job"
}

func (s *Server) handleAPIComfyQueue(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.readComfyQueue(r.Context()))
}

// handleAPIComfyCancel drops a waiting job or interrupts the running one.
func (s *Server) handleAPIComfyCancel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	q := s.readComfyQueue(r.Context())
	i := slices.IndexFunc(q.Jobs, func(j comfyJob) bool { return j.ID == id })
	if i < 0 {
		swaputil.SendResponse(w, r, http.StatusNotFound, "ComfyUI job not found")
		return
	}
	path, payload := "/queue", any(map[string][]string{"delete": {id}})
	if q.Jobs[i].State == swaputil.PhaseRunning {
		path, payload = "/interrupt", map[string]string{"prompt_id": id}
	}
	if err := s.postComfy(r.Context(), path, payload); err != nil {
		swaputil.SendResponse(w, r, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, map[string]string{"msg": "ok"})
}

func (s *Server) postComfy(ctx context.Context, path string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, comfyTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.comfyURL()+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("ComfyUI: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("ComfyUI answered %s", resp.Status)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
