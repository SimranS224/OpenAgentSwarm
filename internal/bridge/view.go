package bridge

// Entries returns up to limit raw log entries from index from, as the bridge verified and replayed them.
func (b *Bridge) Entries(from int64, limit int) [][]byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out [][]byte
	for i := max(from, 0); i < int64(len(b.raws)) && len(out) < limit; i++ {
		out = append(out, b.raws[i])
	}
	return out
}
