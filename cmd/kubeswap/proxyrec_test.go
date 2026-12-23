package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStatusRecorder_InterimStatusIsNotStarted(t *testing.T) {
	rec := &statusRecorder{ResponseWriter: httptest.NewRecorder()}
	rec.WriteHeader(http.StatusContinue)
	if rec.wrote {
		t.Error("100 Continue counts as a started response")
	}
	rec.WriteHeader(http.StatusBadGateway)
	if !rec.wrote {
		t.Error("a final status does not count as a started response")
	}
}
