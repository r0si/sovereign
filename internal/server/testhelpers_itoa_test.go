package server

// itoaUint renders a task/agent id without allocating, for tests that build ids into
// strings. It used to live in a deleted CSV quoting test; the bundle tests still need it.
func itoaUint(v uint) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
