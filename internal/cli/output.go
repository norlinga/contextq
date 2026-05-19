package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/norlinga/contextq/internal/domain"
	"github.com/norlinga/contextq/internal/store"
)

type errorResponse struct {
	Code  string `json:"code"`
	Error string `json:"error"`
}

func writeError(w io.Writer, err error, asJSON bool) error {
	if asJSON {
		return writeJSON(w, errorResponse{Code: errorCode(err), Error: err.Error()})
	}
	_, writeErr := fmt.Fprintln(w, err)
	return writeErr
}

func errorCode(err error) string {
	switch {
	case errors.Is(err, store.ErrQueueNotFound):
		return "queue_not_found"
	case errors.Is(err, store.ErrQueueNameAmbiguous):
		return "queue_name_ambiguous"
	case errors.Is(err, store.ErrDuplicateAvailableKey):
		return "duplicate_available_key"
	case errors.Is(err, store.ErrNoAvailableItems):
		return "no_available_items"
	case errors.Is(err, store.ErrInvalidStateTransition):
		return "invalid_state_transition"
	case errors.Is(err, store.ErrNoActiveLifecycle):
		return "no_active_lifecycle"
	case errors.Is(err, store.ErrForceRequired):
		return "force_required"
	default:
		return "error"
	}
}

func writeItem(w io.Writer, asJSON bool, item domain.Item) error {
	if asJSON {
		return writeJSON(w, item)
	}
	_, err := fmt.Fprintf(w, "%s\t%s\t%s\n", item.ID, item.State, item.Key)
	return err
}

func writeJSON(w io.Writer, v interface{}) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
