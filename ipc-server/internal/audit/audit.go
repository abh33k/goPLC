package audit

import (
	"fmt"
	"io"
	"strings"
	"sync/atomic"

	"github.com/abheek/goPLC/shared/config"
)

var current atomic.Pointer[Store]

func Configure(cfg config.AuditConfig) error {
	store, err := Open(cfg)
	if err != nil {
		return err
	}
	old := current.Swap(store)
	if old != nil {
		_ = old.Close()
	}
	return nil
}

func StoreInstance() *Store { return current.Load() }

func Record(in Input) {
	if store := current.Load(); store != nil {
		_, _ = store.Record(in)
	}
}

// PLC returns the audit source/target label for a PLC identifier, e.g.
// "plc.M1" -> "PLC M1".
func PLC(plcID string) string {
	if plcID == "" {
		return "PLC"
	}
	if short, ok := strings.CutPrefix(plcID, "plc."); ok {
		plcID = short
	}
	return "PLC " + plcID
}

func Export(w io.Writer, beforeID int64, from, to, eventType, target string) error {
	store := current.Load()
	if store == nil {
		return fmt.Errorf("audit store is not configured")
	}
	for {
		entries, more, err := store.List(beforeID, 500, from, to, eventType, target)
		if err != nil {
			return err
		}
		for _, e := range entries {
			fmt.Fprintf(w, "%s | %s | %s -> %s | OPERATOR=%s | ENDPOINT=%s | SUCCESS=%t | CORRELATION=%s\n", e.Timestamp, e.EventType, e.Source, e.Target, e.Operator, e.Endpoint, e.Success, e.CorrelationID)
			if e.Data != "" {
				fmt.Fprintf(w, "  data=%s\n", e.Data)
			}
			if e.Details != "" {
				fmt.Fprintf(w, "  details=%s\n", e.Details)
			}
		}
		if !more || len(entries) == 0 {
			break
		}
		beforeID = entries[len(entries)-1].ID
	}
	return nil
}
