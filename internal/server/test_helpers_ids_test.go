package server

// uintToStr formats an id for gin path params without importing strconv in
// every test file. It used to live in handlers_phishing_test.go, which was
// removed with the phishing admin API; several tests still need it.
func uintToStr(v uint) string {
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

// containsString reports whether needle is in hay. It used to live in
// handlers_packer_test.go, which was removed with the unrouted packer API;
// topology and task-type cache tests still use it.
func containsString(hay []string, needle string) bool {
	for _, s := range hay {
		if s == needle {
			return true
		}
	}
	return false
}
