package printer

import "log"

// SendToPrinter logs a print job. TCP send to a physical printer is not
// implemented yet; label output is recorded here for Phase 2 development.
func SendToPrinter(hostPort string, data []byte) error {
	log.Printf("PRINT -> %s (%d bytes)", hostPort, len(data))
	//log.Printf("PRINT content: %s", string(data))
	log.Printf("PRINT job logged for %s (TCP send disabled - no printer available)", hostPort)
	return nil
}
