package tenants

import (
	"net/http"
	"strconv"

	"github.com/mostlygeek/llama-swap/internal/swaputil"
)

// refusalRetryAfter is the Retry-After, in seconds, of a refused request. It is
// over 60 so that a client which defers long waits, as Hindsight does, puts the
// job back in its queue instead of using up its retries.
const refusalRetryAfter = 65

const (
	codeBlocked          = "tenant_blocked"
	codeConditionPending = "tenant_condition_pending"
	codeVRAMReserve      = "tenant_vram_reserve"
)

func refusalHeader() http.Header {
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	h.Set("Retry-After", strconv.Itoa(refusalRetryAfter))
	return h
}

func refusalBody(message, code string) []byte {
	return swaputil.NewErrorEnvelope(http.StatusTooManyRequests, message, code).JSON()
}

var (
	_ swaputil.Refusal = (*BlockedError)(nil)
	_ swaputil.Refusal = (*PendingError)(nil)
	_ swaputil.Refusal = (*ReserveError)(nil)
)
