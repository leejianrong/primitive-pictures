package primitive

import (
	"fmt"
	"math"

	"github.com/fogleman/gg"
)

// Stipple is a circle constrained to a jittered grid cell, for a
// pointillism/stipple mode (ADR-0003, docs/adr/0003-pointillism-constrained-random.md).
//
// Anchor{X,Y} is the cell's jittered center, fixed at construction. Mutate()
// only ever moves X,Y within JitterRadius of the anchor and R within
// [MinR,MaxR] -- unlike Ellipse.Mutate, which lets a shape drift anywhere on
// the canvas over successive hill-climb steps. That's the whole mechanism:
// reuse the existing competitive search (Model.Step/Worker, untouched), just
// constrain where a candidate shape is allowed to live.
type Stipple struct {
	Worker           *Worker
	AnchorX, AnchorY int
	X, Y             int
	R                int
	MinR, MaxR       int
	// FX, FY scale R into the x and y radii (RX = R*FX, RY = R*FY). Both stay
	// within [1-Deform, 1+Deform]; with Deform 0 they are exactly 1 (a circle).
	FX, FY       float64
	Deform       float64
	JitterRadius int
}

// DefaultStippleGrid/DefaultStippleJitter are used when a Worker's own
// StippleGrid is unset (<=0) -- keeps NewRandomStipple safe to call even if
// the caller forgot to configure it.
const (
	DefaultStippleGrid   = 16
	DefaultStippleJitter = 3
	// DefaultStippleDeform is the CLI default; a Worker with StippleDeform 0
	// still gets perfect circles.
	DefaultStippleDeform = 0.3
)

func (s *Stipple) rx() float64 { return float64(s.R) * s.FX }
func (s *Stipple) ry() float64 { return float64(s.R) * s.FY }

func randomFactor(rnd interface{ Float64() float64 }, deform float64) float64 {
	return 1 + (rnd.Float64()*2-1)*deform
}

func NewRandomStipple(worker *Worker) *Stipple {
	rnd := worker.Rnd

	grid := worker.StippleGrid
	if grid <= 0 {
		grid = DefaultStippleGrid
	}
	jitter := worker.StippleJitter
	if jitter < 0 {
		jitter = 0
	}
	// Keep jitter from spilling meaningfully into a neighboring cell -- that
	// would erode the "regular spacing" this mode exists for.
	if jitter*2 > grid {
		jitter = grid / 2
	}

	cols := worker.W / grid
	if cols < 1 {
		cols = 1
	}
	rows := worker.H / grid
	if rows < 1 {
		rows = 1
	}
	cellX := rnd.Intn(cols)
	cellY := rnd.Intn(rows)
	anchorX := clampInt(cellX*grid+grid/2, 0, worker.W-1)
	anchorY := clampInt(cellY*grid+grid/2, 0, worker.H-1)

	x, y := anchorX, anchorY
	if jitter > 0 {
		x = clampInt(anchorX+rnd.Intn(2*jitter+1)-jitter, 0, worker.W-1)
		y = clampInt(anchorY+rnd.Intn(2*jitter+1)-jitter, 0, worker.H-1)
	}

	minR := 1
	maxR := grid / 2
	if maxR < minR {
		maxR = minR
	}
	r := rnd.Intn(maxR-minR+1) + minR

	deform := math.Min(math.Max(worker.StippleDeform, 0), 0.9)
	fx, fy := 1.0, 1.0
	if deform > 0 {
		fx, fy = randomFactor(rnd, deform), randomFactor(rnd, deform)
	}

	return &Stipple{
		FX:           fx,
		FY:           fy,
		Deform:       deform,
		Worker:       worker,
		AnchorX:      anchorX,
		AnchorY:      anchorY,
		X:            x,
		Y:            y,
		R:            r,
		MinR:         minR,
		MaxR:         maxR,
		JitterRadius: jitter,
	}
}

func (s *Stipple) Draw(dc *gg.Context, scale float64) {
	dc.DrawEllipse(float64(s.X), float64(s.Y), s.rx(), s.ry())
	dc.Fill()
}

func (s *Stipple) SVG(attrs string) string {
	if s.FX == 1 && s.FY == 1 {
		return fmt.Sprintf(
			"<circle %s cx=\"%d\" cy=\"%d\" r=\"%d\" />",
			attrs, s.X, s.Y, s.R)
	}
	return fmt.Sprintf(
		"<ellipse %s cx=\"%d\" cy=\"%d\" rx=\"%.2f\" ry=\"%.2f\" />",
		attrs, s.X, s.Y, s.rx(), s.ry())
}

func (s *Stipple) Copy() Shape {
	a := *s
	return &a
}

func (s *Stipple) Mutate() {
	rnd := s.Worker.Rnd
	n := 2
	if s.Deform > 0 {
		n = 3
	}
	switch rnd.Intn(n) {
	case 0:
		if s.JitterRadius > 0 {
			s.X = clampInt(s.AnchorX+rnd.Intn(2*s.JitterRadius+1)-s.JitterRadius, 0, s.Worker.W-1)
			s.Y = clampInt(s.AnchorY+rnd.Intn(2*s.JitterRadius+1)-s.JitterRadius, 0, s.Worker.H-1)
		}
	case 1:
		spread := float64(s.MaxR-s.MinR+1) * 0.5
		delta := int(rnd.NormFloat64() * spread)
		s.R = clampInt(s.R+delta, s.MinR, s.MaxR)
	case 2:
		s.FX, s.FY = randomFactor(rnd, s.Deform), randomFactor(rnd, s.Deform)
	}
}

func (s *Stipple) Rasterize() []Scanline {
	w := s.Worker.W
	h := s.Worker.H
	lines := s.Worker.Lines[:0]
	rx, ry := s.rx(), s.ry()
	for dy := 0; dy <= int(ry); dy++ {
		y1 := s.Y - dy
		y2 := s.Y + dy
		if (y1 < 0 || y1 >= h) && (y2 < 0 || y2 >= h) {
			continue
		}
		t := float64(dy) / ry
		if t >= 1 && dy > 0 {
			continue
		}
		sx := int(rx * math.Sqrt(1-t*t))
		x1 := s.X - sx
		x2 := s.X + sx
		if x1 < 0 {
			x1 = 0
		}
		if x2 >= w {
			x2 = w - 1
		}
		if y1 >= 0 && y1 < h {
			lines = append(lines, Scanline{y1, x1, x2, 0xffff})
		}
		if y2 >= 0 && y2 < h && dy > 0 {
			lines = append(lines, Scanline{y2, x1, x2, 0xffff})
		}
	}
	return lines
}
