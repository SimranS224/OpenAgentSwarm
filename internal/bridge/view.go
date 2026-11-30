package bridge

// LogEntry is one entry as the bridge verified and replayed it. Refused marks an entry the rules refused: it raised
// an alarm and changed nothing.
type LogEntry struct {
	Raw     []byte
	Refused bool
}

// Entries returns up to limit log entries from index from.
func (b *Bridge) Entries(from int64, limit int) []LogEntry {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []LogEntry
	for i := max(from, 0); i < int64(len(b.raws)) && len(out) < limit; i++ {
		out = append(out, LogEntry{Raw: b.raws[i], Refused: b.refused[i]})
	}
	return out
}

// EntryCount is how many entries the bridge has replayed.
func (b *Bridge) EntryCount() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return int64(len(b.raws))
}
