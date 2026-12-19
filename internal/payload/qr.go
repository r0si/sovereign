package payload

// Minimal QR Code (ISO/IEC 18004) encoder for operator landing URLs, written
// in pure Go with no third-party dependency. Byte mode only, error-correction
// level L, versions 1..10 (up to 271 bytes). EncodeQRMatrix returns the module
// matrix; RenderQRSVG renders it as a self-contained SVG string.
//
// Used by the delivery-kit endpoint and the QR route: the URL is the
// operator's landing page; QR does not shorten or hide it.

import (
	"fmt"
	"strings"
)

// qrVersionLayout describes one version's data/ecc blocks for EC level L.
type qrVersionLayout struct {
	totalCodewords int
	dataCodewords  int
	eccPerBlock    int
	blocks         [][2]int // {count, dataCodewords per block}
	align          []int
}

var qrVersionTable = []qrVersionLayout{
	// v1
	{26, 19, 7, [][2]int{{1, 19}}, nil},
	// v2
	{44, 34, 10, [][2]int{{1, 34}}, []int{18}},
	// v3
	{70, 55, 15, [][2]int{{1, 55}}, []int{22}},
	// v4
	{100, 80, 20, [][2]int{{1, 80}}, []int{26}},
	// v5
	{134, 108, 26, [][2]int{{1, 108}}, []int{30}},
	// v6
	{172, 136, 18, [][2]int{{2, 68}}, []int{34}},
	// v7
	{196, 156, 20, [][2]int{{2, 78}}, []int{6, 22, 38}},
	// v8
	{242, 194, 24, [][2]int{{2, 97}}, []int{6, 24, 42}},
	// v9
	{292, 232, 30, [][2]int{{2, 116}}, []int{6, 26, 46}},
	// v10
	{346, 274, 18, [][2]int{{2, 68}, {2, 69}}, []int{6, 28, 50}},
}

// GF(256) arithmetic with the QR polynomial x^8+x^4+x^3+x^2+1 (0x11d).
var (
	qrGFExp [512]byte
	qrGFLog [256]byte
)

func init() {
	x := 1
	for i := 0; i < 255; i++ {
		qrGFExp[i] = byte(x)
		qrGFLog[x] = byte(i)
		x <<= 1
		if x&0x100 != 0 {
			x ^= 0x11d
		}
	}
	for i := 255; i < 512; i++ {
		qrGFExp[i] = qrGFExp[i-255]
	}
}

func qrGFMul(a, b byte) byte {
	if a == 0 || b == 0 {
		return 0
	}
	return qrGFExp[int(qrGFLog[a])+int(qrGFLog[b])]
}

// qrRSGenerator returns the generator polynomial coefficients for degree n.
func qrRSGenerator(n int) []byte {
	g := []byte{1}
	for i := 0; i < n; i++ {
		// multiply g by (x - alpha^i)
		ng := make([]byte, len(g)+1)
		for j := range g {
			ng[j] ^= g[j]
			ng[j+1] ^= qrGFMul(g[j], qrGFExp[i])
		}
		g = ng
	}
	return g
}

// qrRSEncode computes the Reed-Solomon remainder of data (n ecc bytes).
func qrRSEncode(data []byte, n int) []byte {
	g := qrRSGenerator(n)
	rem := make([]byte, n)
	for _, b := range data {
		factor := b ^ rem[0]
		copy(rem, rem[1:])
		rem[n-1] = 0
		if factor != 0 {
			for j := 0; j < n; j++ {
				rem[j] ^= qrGFMul(g[j+1], factor)
			}
		}
	}
	return rem
}

// qrBCHRemainder computes the remainder of value shifted by polyBits with the
// generator polynomial poly (for format/version info).
func qrBCHRemainder(value uint32, poly uint32, polyBits int) uint32 {
	rem := value
	for i := 0; i < polyBits; i++ {
		rem = (rem << 1) ^ ((rem >> (polyBits - 1)) * poly)
	}
	return rem & ((1 << uint(polyBits)) - 1)
}

func qrFormatBits(mask int) uint32 {
	// EC level L = 01; format data = (ec level bits << 3) | mask
	data := uint32(0x08 | mask) // 01 << 3 | mask
	// qrBCHRemainder already multiplies the value by x^10 (it loops
	// polyBits times), so the returned value is the plain 10-bit remainder.
	rem := qrBCHRemainder(data, 0x537, 10)
	data = (data << 10) | (rem & 0x3ff)
	return data ^ 0x5412
}

func qrVersionBits(version int) uint32 {
	rem := qrBCHRemainder(uint32(version), 0x1f25, 12)
	return (uint32(version) << 12) | rem
}

// qrMatrix type: true = dark module.
type qrMatrix [][]bool

func qrNewMatrix(size int) qrMatrix {
	m := make(qrMatrix, size)
	for i := range m {
		m[i] = make([]bool, size)
	}
	return m
}

// EncodeQRMatrix encodes text as a QR matrix.
func EncodeQRMatrix(text string) (qrMatrix, error) {
	if len(text) == 0 {
		return nil, fmt.Errorf("qr: empty text")
	}
	if len(text) > 271 {
		return nil, fmt.Errorf("qr: text too long (%d bytes; max 271 at EC level L)", len(text))
	}
	if !qrIsAllByteMode(text) {
		return nil, fmt.Errorf("qr: only byte-mode text is supported")
	}
	data := []byte(text)
	version := 0
	var layout qrVersionLayout
	for v, l := range qrVersionTable {
		ccBits := 8
		if v+1 >= 10 {
			ccBits = 16
		}
		needed := 4 + ccBits + 8*len(data)
		if needed <= l.dataCodewords*8 {
			version = v + 1
			layout = l
			break
		}
	}
	if version == 0 {
		return nil, fmt.Errorf("qr: text too long for versions 1..10")
	}

	// Bit stream: mode 0100, count, data, terminator, pad.
	bits := make([]int, 0, layout.dataCodewords*8)
	push := func(val uint32, n int) {
		for i := n - 1; i >= 0; i-- {
			bits = append(bits, int((val>>uint(i))&1))
		}
	}
	push(0b0100, 4)
	if version >= 10 {
		push(uint32(len(data)), 16)
	} else {
		push(uint32(len(data)), 8)
	}
	for _, b := range data {
		push(uint32(b), 8)
	}
	// terminator (up to 4 zeros)
	for i := 0; i < 4 && len(bits) < layout.dataCodewords*8; i++ {
		bits = append(bits, 0)
	}
	// pad to byte boundary
	for len(bits)%8 != 0 {
		bits = append(bits, 0)
	}
	codewords := make([]byte, 0, layout.dataCodewords)
	for i := 0; i+8 <= len(bits); i += 8 {
		var v byte
		for j := 0; j < 8; j++ {
			v = v<<1 | byte(bits[i+j])
		}
		codewords = append(codewords, v)
	}
	pads := []byte{0xec, 0x11}
	pi := 0
	for len(codewords) < layout.dataCodewords {
		codewords = append(codewords, pads[pi%2])
		pi++
	}

	// Split data into blocks, compute ECC per block, then interleave.
	type block struct {
		data []byte
		ecc  []byte
	}
	blocks := make([]block, 0, 4)
	pos := 0
	for _, spec := range layout.blocks {
		count, dlen := spec[0], spec[1]
		for i := 0; i < count; i++ {
			d := make([]byte, dlen)
			copy(d, codewords[pos:pos+dlen])
			pos += dlen
			blocks = append(blocks, block{data: d, ecc: qrRSEncode(d, layout.eccPerBlock)})
		}
	}
	// interleave data codewords
	interleaved := make([]byte, 0, layout.totalCodewords)
	maxData := 0
	for _, b := range blocks {
		if len(b.data) > maxData {
			maxData = len(b.data)
		}
	}
	for i := 0; i < maxData; i++ {
		for _, b := range blocks {
			if i < len(b.data) {
				interleaved = append(interleaved, b.data[i])
			}
		}
	}
	for i := 0; i < layout.eccPerBlock; i++ {
		for _, b := range blocks {
			interleaved = append(interleaved, b.ecc[i])
		}
	}

	size := 17 + 4*version
	m := qrNewMatrix(size)
	// function-module marker matrix (true where reserved)
	reserved := make([][]bool, size)
	for i := range reserved {
		reserved[i] = make([]bool, size)
	}
	setFunc := func(r, c int, dark bool) {
		if r < 0 || c < 0 || r >= size || c >= size {
			return
		}
		m[r][c] = dark
		reserved[r][c] = true
	}
	// Finder patterns + separators
	placeFinder := func(r0, c0 int) {
		for dr := -1; dr <= 7; dr++ {
			for dc := -1; dc <= 7; dc++ {
				r, c := r0+dr, c0+dc
				if r < 0 || c < 0 || r >= size || c >= size {
					continue
				}
				dark := false
				if dr >= 0 && dc >= 0 && dr < 7 && dc < 7 {
					ring := dr == 0 || dr == 6 || dc == 0 || dc == 6
					core := dr >= 2 && dr <= 4 && dc >= 2 && dc <= 4
					dark = ring || core
				}
				setFunc(r, c, dark)
			}
		}
	}
	placeFinder(0, 0)
	placeFinder(0, size-7)
	placeFinder(size-7, 0)
	// Alignment patterns
	for _, cr := range layout.align {
		for _, cc := range layout.align {
			// skip positions overlapping finder patterns
			if (cr == 6 && cc == 6) || (cr == 6 && cc == size-7) || (cr == size-7 && cc == 6) {
				continue
			}
			for dr := -2; dr <= 2; dr++ {
				for dc := -2; dc <= 2; dc++ {
					dark := dr == -2 || dr == 2 || dc == -2 || dc == 2 || (dr == 0 && dc == 0)
					setFunc(cr+dr, cc+dc, dark)
				}
			}
		}
	}
	// Timing patterns (row 6 and col 6)
	for i := 8; i < size-8; i++ {
		if i%2 == 0 {
			setFunc(6, i, true)
			setFunc(i, 6, true)
		} else {
			setFunc(6, i, false)
			setFunc(i, 6, false)
		}
	}
	// Dark module
	setFunc(size-8, 8, true)
	// Reserve format info areas
	for i := 0; i < 9; i++ {
		if i == 6 {
			continue
		}
		setFunc(8, i, false)
		setFunc(i, 8, false)
	}
	for i := 0; i < 8; i++ {
		setFunc(8, size-1-i, false)
	}
	for i := 0; i < 7; i++ {
		setFunc(size-1-i, 8, false)
	}
	// Version info (v>=7)
	if version >= 7 {
		vbits := qrVersionBits(version)
		for i := 0; i < 18; i++ {
			bit := (vbits>>uint(i))&1 == 1
			r := i / 3
			c := size - 11 + i%3
			setFunc(r, c, bit)
			setFunc(c, r, bit)
		}
	}

	// Place data bits in zigzag columns, skipping column 6.
	dataBitIdx := 0
	totalDataBits := len(interleaved) * 8
	bitAt := func(idx int) bool {
		if idx >= totalDataBits {
			return false
		}
		return (interleaved[idx/8]>>uint(7-idx%8))&1 == 1
	}
	upward := true
	for col := size - 1; col > 0; col -= 2 {
		if col == 6 {
			col--
		}
		for i := 0; i < size; i++ {
			var r int
			if upward {
				r = size - 1 - i
			} else {
				r = i
			}
			for dc := 0; dc < 2; dc++ {
				c := col - dc
				if reserved[r][c] {
					continue
				}
				m[r][c] = bitAt(dataBitIdx)
				dataBitIdx++
			}
		}
		upward = !upward
	}

	// Choose best mask.
	bestMask := 0
	bestPenalty := -1
	var bestMatrix qrMatrix
	for mask := 0; mask < 8; mask++ {
		cand := qrNewMatrix(size)
		for r := 0; r < size; r++ {
			for c := 0; c < size; c++ {
				cand[r][c] = m[r][c]
				if !reserved[r][c] && qrMask(mask, r, c) {
					cand[r][c] = !cand[r][c]
				}
			}
		}
		qrApplyFormat(cand, reserved, mask, size)
		pen := qrPenalty(cand, size)
		if bestPenalty < 0 || pen < bestPenalty {
			bestPenalty = pen
			bestMask = mask
			bestMatrix = cand
		}
	}
	_ = bestMask
	return bestMatrix, nil
}

func qrIsAllByteMode(text string) bool {
	for _, r := range text {
		if r > 0x7e || r < 0x20 {
			return false
		}
	}
	return true
}

func qrMask(mask, r, c int) bool {
	switch mask {
	case 0:
		return (r+c)%2 == 0
	case 1:
		return r%2 == 0
	case 2:
		return c%3 == 0
	case 3:
		return (r+c)%3 == 0
	case 4:
		return (r/2+c/3)%2 == 0
	case 5:
		return (r*c)%2+(r*c)%3 == 0
	case 6:
		return ((r*c)%2+(r*c)%3)%2 == 0
	case 7:
		return ((r+c)%2+(r*c)%3)%2 == 0
	}
	return false
}

// qrApplyFormat writes the 15-bit format info for the given mask into both
// locations (top-left and the split around the bottom-left/top-right finders).
// Bit i of qrFormatBits is placed as in the reference layout: column 8 holds
// bits 0..5 at rows 0..5, bit 6 at row 7, bit 7 at row 8 and bits 8..14 at
// rows size-7..size-1; row 8 holds bits 0..7 at columns size-1..size-8, bit 8
// at column 7 and bits 9..14 at columns 5..0.
func qrApplyFormat(m qrMatrix, reserved [][]bool, mask, size int) {
	bits := qrFormatBits(mask)
	for i := 0; i < 15; i++ {
		bit := (bits>>uint(i))&1 == 1
		var r int
		switch {
		case i < 6:
			r = i
		case i < 8:
			r = i + 1
		default:
			r = size - 15 + i
		}
		m[r][8] = bit
	}
	for i := 0; i < 15; i++ {
		bit := (bits>>uint(i))&1 == 1
		var c int
		switch {
		case i < 8:
			c = size - 1 - i
		case i == 8:
			c = 7
		default:
			c = 14 - i
		}
		m[8][c] = bit
	}
}

func qrPenalty(m qrMatrix, size int) int {
	pen := 0
	// Rule 1: rows/cols runs >= 5
	for dir := 0; dir < 2; dir++ {
		for i := 0; i < size; i++ {
			run := 1
			var prev bool
			for j := 0; j < size; j++ {
				var v bool
				if dir == 0 {
					v = m[i][j]
				} else {
					v = m[j][i]
				}
				if j == 0 {
					prev = v
					continue
				}
				if v == prev {
					run++
				} else {
					if run >= 5 {
						pen += 3 + run - 5
					}
					run = 1
					prev = v
				}
			}
			if run >= 5 {
				pen += 3 + run - 5
			}
		}
	}
	// Rule 2: 2x2 same-color blocks
	for r := 0; r+1 < size; r++ {
		for c := 0; c+1 < size; c++ {
			v := m[r][c]
			if m[r][c+1] == v && m[r+1][c] == v && m[r+1][c+1] == v {
				pen += 3
			}
		}
	}
	// Rule 3: finder-like patterns
	pattern := []bool{true, false, true, true, true, false, true, false, false, false, false}
	patternRev := []bool{false, false, false, false, true, false, true, true, true, false, true}
	match := func(get func(int) bool, start int) (a, b bool) {
		a, b = true, true
		for k := 0; k < 11; k++ {
			v := get(start + k)
			if v != pattern[k] {
				a = false
			}
			if v != patternRev[k] {
				b = false
			}
		}
		return
	}
	for r := 0; r < size; r++ {
		for c := 0; c+11 <= size; c++ {
			a, b := match(func(k int) bool { return m[r][k] }, c)
			if a {
				pen += 40
			}
			if b {
				pen += 40
			}
		}
	}
	for c := 0; c < size; c++ {
		for r := 0; r+11 <= size; r++ {
			a, b := match(func(k int) bool { return m[k][c] }, r)
			if a {
				pen += 40
			}
			if b {
				pen += 40
			}
		}
	}
	// Rule 4: dark proportion
	dark := 0
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			if m[r][c] {
				dark++
			}
		}
	}
	total := size * size
	percent := dark * 100 / total
	k := percent - 50
	if k < 0 {
		k = -k
	}
	pen += (k / 5) * 10
	return pen
}

// RenderQRSVG renders the QR matrix as an SVG document with a 4-module quiet
// zone. Fixed scale 8 px/module is used for crisp rendering in HTML dialogs.
func RenderQRSVG(m qrMatrix, scale, quiet int) string {
	size := len(m)
	if scale <= 0 {
		scale = 8
	}
	if quiet < 0 {
		quiet = 4
	}
	full := (size + 2*quiet) * scale
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" shape-rendering="crispEdges">`, full, full, full, full)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="#ffffff"/>`, full, full)
	b.WriteString(`<path d="`)
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			if !m[r][c] {
				continue
			}
			x := (c + quiet) * scale
			y := (r + quiet) * scale
			fmt.Fprintf(&b, "M%d %dh%dv%dh-%dz", x, y, scale, scale, scale)
		}
	}
	b.WriteString(`" fill="#000000"/></svg>`)
	return b.String()
}

// QRForURL encodes a landing URL to an SVG string.
func QRForURL(url string) (string, error) {
	m, err := EncodeQRMatrix(url)
	if err != nil {
		return "", err
	}
	return RenderQRSVG(m, 8, 4), nil
}
