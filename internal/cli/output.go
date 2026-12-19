package cli

import (
	"encoding/json"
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

func errorCode(err error) string { return store.ErrorCode(err) }

func writeItem(w io.Writer, asJSON bool, item domain.Item) error {
	if asJSON {
		return writeJSON(w, item)
	}
	_, err := fmt.Fprintf(w, "%s\t%s\t%s\n", item.ID, item.State, item.Key)
	return err
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
