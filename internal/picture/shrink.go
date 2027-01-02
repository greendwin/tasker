package picture

import (
	"bytes"
	"cmp"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"slices"
)

// maxColours is what one byte a pixel can hold; more would double the file.
const maxColours = 256

// Flat colours get at most a quarter of the palette, and only when they fill at
// least one pixel in flatShare.
const (
	maxFlat   = maxColours / 4
	flatShare = 2000
)

// maxTally is the most colours counted at once while looking for flat ones. It
// has to be above flatShare, or a flat colour could be pushed out.
const maxTally = 2 * flatShare

// shrink re-encodes an image as a PNG with at most maxColours colours. There is
// no dithering: it blurs text and makes the file larger.
func shrink(data []byte) ([]byte, error) {
	m, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	pix := pixels(m)
	out := image.NewPaletted(image.Rect(0, 0, m.Bounds().Dx(), m.Bounds().Dy()), nil)
	if !mapExact(out, pix) {
		mapNearest(out, pix)
	}

	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, out); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// pixels returns the image as rows of R, G, B, A bytes, not premultiplied. It
// may overwrite m, whose pixels are large, rather than copy it.
func pixels(m image.Image) []uint8 {
	b := m.Bounds()
	if m, ok := m.(*image.NRGBA); ok && m.Stride == 4*b.Dx() {
		return m.Pix
	}
	if m, ok := m.(*image.NRGBA64); ok && m.Stride == 8*b.Dx() {
		return narrow(m.Pix)
	}
	// Without transparency premultiplied is the same, and much faster.
	if m, ok := m.(*image.RGBA); ok && m.Stride == 4*b.Dx() && m.Opaque() {
		return m.Pix
	}
	if m, ok := m.(*image.RGBA64); ok && m.Stride == 8*b.Dx() && m.Opaque() {
		return narrow(m.Pix)
	}
	if m, ok := m.(interface{ Opaque() bool }); ok && m.Opaque() {
		dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(dst, dst.Rect, m.(image.Image), b.Min, draw.Src)
		return dst.Pix
	}
	// Not draw.Draw, which premultiplies on the way and so loses exact colours.
	pix := make([]uint8, 0, 4*b.Dx()*b.Dy())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(m.At(x, y)).(color.NRGBA)
			pix = append(pix, c.R, c.G, c.B, c.A)
		}
	}
	return pix
}

// narrow turns 16-bit samples into 8-bit ones where they are, each into its high
// byte, which comes first.
func narrow(pix []uint8) []uint8 {
	n := len(pix) / 2
	for i := range n {
		pix[i] = pix[2*i]
	}
	return pix[:n]
}

// mapExact fills out without losing a colour, or reports that there are too many.
func mapExact(out *image.Paletted, pix []uint8) bool {
	index := make(map[color.NRGBA]uint8, maxColours)
	var last color.NRGBA
	var lastIndex uint8
	for i := range out.Pix {
		c := color.NRGBA{pix[4*i], pix[4*i+1], pix[4*i+2], pix[4*i+3]}
		if i == 0 || c != last {
			n, ok := index[c]
			if !ok {
				if len(index) == maxColours {
					return false
				}
				n = uint8(len(index))
				index[c] = n
				out.Palette = append(out.Palette, c)
			}
			last, lastIndex = c, n
		}
		out.Pix[i] = lastIndex
	}
	return true
}

// cell is one histogram entry: the pixels whose channels share their top bits.
type cell struct {
	count int
	sum   [4]int
	mean  [4]float64
	alpha alphaClass
}

// alphaClass keeps invisible and solid pixels exact: averaging them with others
// would tint a transparent background or make a solid one see-through.
type alphaClass int

const (
	solid alphaClass = iota
	invisible
	partial
)

func classOf(alpha uint8) alphaClass {
	switch alpha {
	case 255:
		return solid
	case 0:
		return invisible
	}
	return partial
}

// flatColours returns the colours that fill areas, the most common first. Close
// shades, such as a panel and the page around it, would share a histogram cell
// and come out as one, so these keep a palette entry of their own.
func flatColours(pix []uint8) []color.NRGBA {
	candidates := make(tally)
	eachRun(pix, candidates.add)
	// The tally only says which colours can be flat; now count those exactly.
	counts := make(map[color.NRGBA]int, len(candidates))
	eachRun(pix, func(c color.NRGBA, n int) {
		if _, ok := candidates[c]; ok {
			counts[c] += n
		}
	})

	var flat []color.NRGBA
	for c, n := range counts {
		if n >= len(pix)/4/flatShare {
			flat = append(flat, c)
		}
	}
	slices.SortFunc(flat, func(a, b color.NRGBA) int {
		return cmp.Or(cmp.Compare(counts[b], counts[a]), cmp.Compare(packed(a), packed(b)))
	})
	return flat[:min(len(flat), maxFlat)]
}

// eachRun calls f for each run of one colour, with the number of its pixels
// that equal their left neighbour. A flat area is made of such pixels, and a
// photo, with its millions of colours, has few.
func eachRun(pix []uint8, f func(c color.NRGBA, n int)) {
	last, run := at(pix, 0), 0
	for i := 1; i < len(pix)/4; i++ {
		c := at(pix, i)
		if c == last {
			run++
			continue
		}
		if run > 0 {
			f(last, run)
		}
		last, run = c, 0
	}
	if run > 0 {
		f(last, run)
	}
}

// tally finds the common colours without holding all of them, since a crafted
// image can have a new colour every two pixels (the Misra-Gries method). Any
// colour that makes up more than one pixel in maxTally of those added stays in
// it; the counts are too low once something was pushed out.
type tally map[color.NRGBA]int

func (t tally) add(c color.NRGBA, n int) {
	if _, ok := t[c]; ok || len(t) < maxTally {
		t[c] += n
		return
	}
	// Full: take the same from every colour, the new one included, until one of
	// them is gone.
	least := n
	for _, have := range t {
		if least == 1 {
			break
		}
		least = min(least, have)
	}
	for have := range t {
		if t[have] -= least; t[have] == 0 {
			delete(t, have)
		}
	}
	if n > least {
		t[c] = n - least
	}
}

// at returns pixel i. The colour of an invisible pixel does not matter, so all
// of them are the same.
func at(pix []uint8, i int) color.NRGBA {
	p := pix[4*i : 4*i+4 : 4*i+4]
	if p[3] == 0 {
		return color.NRGBA{}
	}
	return color.NRGBA{p[0], p[1], p[2], p[3]}
}

func packed(c color.NRGBA) uint32 {
	return uint32(c.R)<<24 | uint32(c.G)<<16 | uint32(c.B)<<8 | uint32(c.A)
}

// histogram groups the pixels into cells: one for each flat colour, in that
// order, then one for each group that shares 5 bits a channel. cellOf gives the
// cell of a colour of pix: a list with the cell of every pixel would be as large
// as the image.
func histogram(pix []uint8, flat []color.NRGBA) (cells []cell, cellOf func(color.NRGBA) int32) {
	own := make(map[color.NRGBA]int32, len(flat))
	for i, c := range flat {
		own[c] = int32(i)
		cells = append(cells, cell{alpha: classOf(c.A)})
	}
	index := make([]int32, 3<<20) // cell number plus one, 0 for none yet
	cellOf = func(c color.NRGBA) int32 {
		if n, ok := own[c]; ok {
			return n
		}
		class := classOf(c.A)
		slot := &index[int(class)<<20|int(c.R>>3)<<15|int(c.G>>3)<<10|int(c.B>>3)<<5|int(c.A>>3)]
		if *slot == 0 {
			cells = append(cells, cell{alpha: class})
			*slot = int32(len(cells))
		}
		return *slot - 1
	}
	var last color.NRGBA
	var n int32
	for i := range len(pix) / 4 {
		if c := at(pix, i); i == 0 || c != last {
			last, n = c, cellOf(c)
		}
		cells[n].add(last)
	}
	for i := range cells {
		c := &cells[i]
		for ch := range c.sum {
			c.mean[ch] = float64(c.sum[ch]) / float64(c.count)
		}
	}
	return cells, cellOf
}

func (c *cell) add(p color.NRGBA) {
	c.count++
	c.sum[0] += int(p.R)
	c.sum[1] += int(p.G)
	c.sum[2] += int(p.B)
	c.sum[3] += int(p.A)
}

// mapNearest fills out with the closest colours of a palette made for the image.
func mapNearest(out *image.Paletted, pix []uint8) {
	flat := flatColours(pix)
	cells, cellOf := histogram(pix, flat)
	palette := append(flat, pickColours(cells[len(flat):], maxColours-len(flat))...)
	out.Palette = out.Palette[:0] // mapExact may have started one
	for _, c := range palette {
		out.Palette = append(out.Palette, c)
	}
	nearest := make([]uint8, len(cells))
	for i, c := range cells {
		best := math.Inf(1)
		for n, p := range palette {
			if classOf(p.A) != c.alpha {
				continue
			}
			if d := distance(c.mean, p); d < best {
				best, nearest[i] = d, uint8(n)
			}
		}
	}
	var last color.NRGBA
	var n uint8
	for i := range out.Pix {
		if c := at(pix, i); i == 0 || c != last {
			last, n = c, nearest[cellOf(c)]
		}
		out.Pix[i] = n
	}
}

func distance(a [4]float64, p color.NRGBA) float64 {
	sum := 0.0
	for ch, v := range [4]uint8{p.R, p.G, p.B, p.A} {
		d := a[ch] - float64(v)
		sum += d * d
	}
	return sum
}

// box is a group of cells that will share one colour.
type box struct {
	cells []cell
	axis  int     // the channel with the widest range
	low   float64 // where that range starts
	width float64
	count int
}

func newBox(cells []cell) box {
	b := box{cells: cells}
	for ch := range 4 {
		lo, hi := math.Inf(1), math.Inf(-1)
		for _, c := range cells {
			lo, hi = min(lo, c.mean[ch]), max(hi, c.mean[ch])
		}
		if hi-lo > b.width {
			b.axis, b.low, b.width = ch, lo, hi-lo
		}
	}
	for _, c := range cells {
		b.count += c.count
	}
	return b
}

// urgency orders the boxes for splitting. The range counts for much more than
// the pixels, or a small icon would take the colour of a large area.
func (b box) urgency() float64 {
	return b.width * b.width * math.Sqrt(math.Sqrt(float64(b.count)))
}

// split halves the widest range. The median would be the usual place, but it
// leaves a few pixels of a rare colour together with many of another.
func (b box) split() (box, box) {
	middle := b.low + b.width/2
	var low, high []cell
	for _, c := range b.cells {
		if c.mean[b.axis] <= middle {
			low = append(low, c)
		} else {
			high = append(high, c)
		}
	}
	return newBox(low), newBox(high)
}

// pickColours returns at most n colours that stand for all cells: it starts
// with one box for each alpha class and splits until there are n.
func pickColours(cells []cell, n int) []color.NRGBA {
	byClass := make([][]cell, partial+1)
	for _, c := range cells {
		byClass[c.alpha] = append(byClass[c.alpha], c)
	}
	var boxes []box
	for _, group := range byClass {
		if len(group) > 0 {
			boxes = append(boxes, newBox(group))
		}
	}
	for len(boxes) > 0 && len(boxes) < n {
		next := 0
		for i, b := range boxes {
			if b.urgency() > boxes[next].urgency() {
				next = i
			}
		}
		if boxes[next].width == 0 {
			break
		}
		low, high := boxes[next].split()
		boxes[next] = low
		boxes = append(boxes, high)
	}
	palette := make([]color.NRGBA, len(boxes))
	for i, b := range boxes {
		palette[i] = b.colour()
	}
	return palette
}

// colour is the average of all pixels in the box.
func (b box) colour() color.NRGBA {
	var out [4]uint8
	for ch := range out {
		sum := 0
		for _, c := range b.cells {
			sum += c.sum[ch]
		}
		out[ch] = uint8((sum + b.count/2) / b.count)
	}
	return color.NRGBA{out[0], out[1], out[2], out[3]}
}
