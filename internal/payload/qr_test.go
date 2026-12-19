package payload

// Known-good matrices produced by the Python reference encoder
// (qrcode 8.3.1, ERROR_CORRECT_L, byte mode, border=0). The encoder output
// was verified module-for-module against those matrices and decoded back to
// the original URL with zxing-cpp (see docs/KERNEL_PLUGINS_STRESS.md §6.3).

import (
	"net/url"
	"strings"
	"testing"
)

func qrRowsFromString(s string) []string {
	rows := strings.Split(strings.TrimSpace(s), "\n")
	for i := range rows {
		rows[i] = strings.TrimSpace(rows[i])
	}
	return rows
}

func qrMatrixRows(m qrMatrix) []string {
	rows := make([]string, len(m))
	for r := range m {
		var b strings.Builder
		for c := range m[r] {
			if m[r][c] {
				b.WriteByte('1')
			} else {
				b.WriteByte('0')
			}
		}
		rows[r] = b.String()
	}
	return rows
}

func assertQRMatchesRows(t *testing.T, m qrMatrix, want []string) {
	t.Helper()
	got := qrMatrixRows(m)
	if len(got) != len(want) {
		t.Fatalf("qr: size = %d, want %d", len(got), len(want))
	}
	for r := range want {
		if got[r] != want[r] {
			t.Errorf("qr: row %d\n got %s\nwant %s", r, got[r], want[r])
		}
	}
}

const qrGoldenExampleLanding = `
1111111010011010001111111
1000001001100000101000001
1011101000101110101011101
1011101000001100101011101
1011101001010110101011101
1000001000101010101000001
1111111010101010101111111
0000000010110101100000000
1101101001111000101000001
0101110101001111110111110
0111011100110101110111001
0000110101100010011101111
0010001001011001101100001
1111100110010011100010010
1110001110101111101011111
1001010101110010011101101
1001001010001100111110110
0000000010000000100010110
1111111000110110101010001
1000001001101101100010010
1011101011111011111110000
1011101011010110111000011
1011101001011101010011111
1000001011110001000110111
1111111011011000101001001`

const qrGoldenLoopbackPath = `
1111111011000010001111111
1000001000000010001000001
1011101010011100101011101
1011101011010100101011101
1011101011110101001011101
1000001001001100101000001
1111111010101010101111111
0000000001010011000000000
1111001010000001010011101
0010110001000010000000010
1100111010000010101010000
0010110110011100101101100
1011001011010100101110111
0000010111110111001010001
0111111101101010100000110
1010110100101010101001001
0000011011010101111111111
0000000011001110100010001
1111111001011000101011111
1000001001101010100010011
1011101000111100111110010
1011101010001101001110111
1011101010111100011011110
1000001010100001011010100
1111111011101011000111111`

func TestEncodeQRMatrixMatchesReferenceByteMode(t *testing.T) {
	cases := []struct {
		text  string
		grid  string
		size  int
		label string
	}{
		{"https://example.com/landing", qrGoldenExampleLanding, 25, "v2 landing"},
		{"http://10.0.0.9:8080/p", qrGoldenLoopbackPath, 25, "v2 loopback"},
	}
	for _, tc := range cases {
		m, err := EncodeQRMatrix(tc.text)
		if err != nil {
			t.Fatalf("%s: %v", tc.label, err)
		}
		if len(m) != tc.size {
			t.Fatalf("%s: size = %d, want %d", tc.label, len(m), tc.size)
		}
		assertQRMatchesRows(t, m, qrRowsFromString(tc.grid))
	}
}

func TestEncodeQRMatrixVersionBoundaries(t *testing.T) {
	// Version selection for EC level L in byte mode. Capacity per version in
	// total input bytes (4-bit mode + 8-bit count + data + terminator):
	//   v1 <=17, v2 <=32, v3 <=53, v4 <=78, v5 <=106, v6 <=134,
	//   v7 <=154, v8 <=192, v9 <=230, v10 <=271; 272 is rejected.
	prefix := "https://e.co/"
	cases := []struct {
		total int
		size  int
	}{
		{17, 21}, {18, 25}, {32, 25}, {33, 29}, {53, 29}, {54, 33},
		{78, 33}, {79, 37}, {106, 37}, {107, 41}, {134, 41}, {135, 45},
		{154, 45}, {155, 49}, {192, 49}, {193, 53}, {230, 53}, {231, 57},
		{271, 57},
	}
	for _, tc := range cases {
		text := prefix + strings.Repeat("a", tc.total-len(prefix))
		m, err := EncodeQRMatrix(text)
		if err != nil {
			t.Fatalf("len %d: %v", tc.total, err)
		}
		if got := len(m); got != tc.size {
			t.Fatalf("len %d: size = %d, want %d", tc.total, got, tc.size)
		}
		if got := qrCountDark(m); got == 0 || got == tc.size*tc.size {
			t.Fatalf("len %d: degenerate matrix (dark=%d)", tc.total, got)
		}
	}
	if _, err := EncodeQRMatrix(prefix + strings.Repeat("a", 272-len(prefix))); err == nil {
		t.Fatal("272 bytes should exceed the version 10-L capacity")
	}
}

func qrCountDark(m qrMatrix) int {
	n := 0
	for r := range m {
		for c := range m[r] {
			if m[r][c] {
				n++
			}
		}
	}
	return n
}

func TestEncodeQRMatrixRejects(t *testing.T) {
	bad := []string{"", "https://例子.test/路径", "line1\nline2", strings.Repeat("a", 272)}
	for _, text := range bad {
		if _, err := EncodeQRMatrix(text); err == nil {
			t.Errorf("EncodeQRMatrix(%q) = nil error, want rejection", text)
		}
	}
	// 271 bytes must still encode (v10-L with a 16-bit count field).
	if _, err := EncodeQRMatrix(strings.Repeat("a", 271)); err != nil {
		t.Errorf("271-byte input should encode at level L, got %v", err)
	}
}

func TestQRForURLAndSVG(t *testing.T) {
	const landing = "https://example.com/landing"
	svg, err := QRForURL(landing)
	if err != nil {
		t.Fatalf("QRForURL: %v", err)
	}
	if !strings.HasPrefix(svg, "<svg xmlns=") || !strings.HasSuffix(svg, "</svg>") {
		t.Fatalf("SVG envelope is malformed: %q", svg[:minInt(60, len(svg))])
	}
	if !strings.Contains(svg, `fill="#000000"`) || !strings.Contains(svg, `fill="#ffffff"`) {
		t.Fatalf("SVG must carry a white background and black module path")
	}
	// (25 modules + 8 quiet) * 8 px = 264 px.
	if !strings.Contains(svg, `width="264" height="264"`) {
		t.Fatalf("SVG dimensions are wrong: %q", svg[:minInt(120, len(svg))])
	}
	// Every dark module becomes one "M x y h S v S h -S z" subpath.
	m, _ := EncodeQRMatrix(landing)
	if got, want := strings.Count(svg, "M"), qrCountDark(m); got != want {
		t.Fatalf("SVG subpaths = %d, want %d dark modules", got, want)
	}
	// A custom render (scale 2, quiet 1) must stay consistent with the matrix.
	custom := RenderQRSVG(m, 2, 1)
	if !strings.Contains(custom, `width="54" height="54"`) {
		t.Fatalf("custom render dimensions are wrong: %q", custom[:minInt(80, len(custom))])
	}
	// Control characters and non-byte-mode text are refused.
	for _, bad := range []string{"https://example.com/\x00", "https://例子.test/路径"} {
		if _, err := QRForURL(bad); err == nil {
			t.Errorf("QRForURL(%q) = nil error", bad)
		}
	}
}

func TestQRForURLRejectsControlCharacters(t *testing.T) {
	if _, err := EncodeQRMatrix("https://example.com/\x00"); err == nil {
		t.Error("NUL byte must be rejected")
	}
	urls := []string{"https://example.com/a?b=c", "http://10.0.0.9:8080/p"}
	for _, u := range urls {
		if _, err := url.Parse(u); err != nil {
			t.Fatalf("test URL %q invalid: %v", u, err)
		}
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
