package audit

import (
	"fmt"
	"io"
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

func Export(w io.Writer, beforeID int64, from, to, eventType, plcID string) error {
	store := current.Load()
	if store == nil {
		return fmt.Errorf("audit store is not configured")
	}
	for {
		entries, more, err := store.List(beforeID, 500, from, to, eventType, plcID)
		if err != nil {
			return err
		}
		for _, e := range entries {
			fmt.Fprintf(w, "%s | %s | %s | %s | PLC=%s | OPERATOR=%s | ENDPOINT=%s | SUCCESS=%t | CORRELATION=%s\n", e.Timestamp, e.EventType, e.Source, e.Direction, e.PLCID, e.Operator, e.Endpoint, e.Success, e.CorrelationID)
			if e.RequestData != "" {
				fmt.Fprintf(w, "  request=%s\n", e.RequestData)
			}
			if e.ResponseData != "" {
				fmt.Fprintf(w, "  response=%s\n", e.ResponseData)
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
