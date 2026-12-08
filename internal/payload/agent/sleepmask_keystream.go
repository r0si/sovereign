//go:build linux || windows || darwin

package main

// xorKeystream XORs buf in place with key, repeating the key from its first
// byte on every call.
//
// The index is deliberately local. A cursor kept on the mask state only
// round-trips while len(buf) is an exact multiple of len(key) (the Windows
// buffer is 4096 bytes against a 32-byte key): the encrypt pass would leave the
// cursor at len(buf)%len(key), and the decrypt pass would then start mid-
// keystream and permanently corrupt the parked config. Restarting per call
// makes Encrypt/Decrypt symmetric for any buffer size.
func xorKeystream(buf []byte, key []byte) {
	if len(key) == 0 {
		return
	}
	idx := 0
	for i := range buf {
		buf[i] ^= key[idx]
		idx++
		if idx == len(key) {
			idx = 0
		}
	}
}
