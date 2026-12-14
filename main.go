package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/leejianrong/primitive-pictures/primitive"
	"github.com/nfnt/resize"
)

var (
	Input      string
	Outputs    flagArray
	Background string
	Configs    shapeConfigArray
	Alpha      int
	InputSize  int
	OutputSize int
	Mode       int
	Workers    int
	Nth        int
	Repeat     int
	Grid       int
	Jitter     int
	Deform     float64
	V, VV      bool

	FramesDir         string
	FramesOut         string
	NewShapesPerFrame int
	DropRate          float64
	Resume            bool
	GuidedDrops       bool
)

type flagArray []string

func (i *flagArray) String() string {
	return strings.Join(*i, ", ")
}

func (i *flagArray) Set(value string) error {
	*i = append(*i, value)
	return nil
}

type shapeConfig struct {
	Count  int
	Mode   int
	Alpha  int
	Repeat int
}

type shapeConfigArray []shapeConfig

func (i *shapeConfigArray) String() string {
	return ""
}

func (i *shapeConfigArray) Set(value string) error {
	n, _ := strconv.ParseInt(value, 0, 0)
	*i = append(*i, shapeConfig{int(n), Mode, Alpha, Repeat})
	return nil
}

func init() {
	flag.StringVar(&Input, "i", "", "input image path")
	flag.Var(&Outputs, "o", "output image path")
	flag.Var(&Configs, "n", "number of primitives")
	flag.StringVar(&Background, "bg", "", "background color (hex)")
	flag.IntVar(&Alpha, "a", 128, "alpha value")
	flag.IntVar(&InputSize, "r", 256, "resize large input images to this size")
	flag.IntVar(&OutputSize, "s", 1024, "output image size")
	flag.IntVar(&Mode, "m", 1, "0=combo 1=triangle 2=rect 3=ellipse 4=circle 5=rotatedrect 6=beziers 7=rotatedellipse 8=polygon 9=stipple")
	flag.IntVar(&Workers, "j", 0, "number of parallel workers (default uses all cores)")
	flag.IntVar(&Nth, "nth", 1, "save every Nth frame (put \"%d\" in path)")
	flag.IntVar(&Repeat, "rep", 0, "add N extra shapes per iteration with reduced search")
	flag.IntVar(&Grid, "grid", primitive.DefaultStippleGrid, "stipple mode (9): grid cell size in pixels")
	flag.Float64Var(&Deform, "deform", primitive.DefaultStippleDeform, "stipple mode (9): max deformation of each point as a fraction of its radius (0 = perfect circles, 0.5 = up to +/-50% per axis)")
	flag.IntVar(&Jitter, "jitter", primitive.DefaultStippleJitter, "stipple mode (9): max jitter from grid center, in pixels")
	flag.StringVar(&FramesDir, "frames", "", "frame-sequence mode: directory of ordered frame images (use with -out, -n)")
	flag.StringVar(&FramesOut, "out", "", "frame-sequence mode: output directory for per-frame PNG/SVG and frames.json")
	flag.IntVar(&NewShapesPerFrame, "new-shapes-per-frame", -1, "frame-sequence mode: new shapes added per frame after the first (-n sets the first frame's count); default -1 = drop-rate x n, which holds the shape count steady")
	flag.Float64Var(&DropRate, "drop-rate", 0.3, "frame-sequence mode: fraction (0-1) of the previous frame's shapes randomly dropped before adding new ones (higher = more dynamic); shape count settles near new-shapes-per-frame/drop-rate")
	flag.BoolVar(&GuidedDrops, "guided-drops", false, "frame-sequence mode: drop the carried shapes that match the new frame worst instead of random ones (-drop-rate still sets how many)")
	flag.BoolVar(&Resume, "resume", false, "frame-sequence mode: skip leading frames already written to -out (the next frame restarts cold)")
	flag.BoolVar(&V, "v", false, "verbose")
	flag.BoolVar(&VV, "vv", false, "very verbose")
}

// flagProblems returns one message per invalid flag combination. It is pure so
// it can be tested without parsing os.Args.
func flagProblems(framesMode bool, grid, jitter int, deform float64, guided, resume bool) []string {
	var p []string
	if grid < 1 {
		p = append(p, "-grid must be >= 1")
	}
	if jitter < 0 {
		p = append(p, "-jitter must be >= 0")
	}
	if deform < 0 || deform > 1 {
		p = append(p, "-deform must be between 0 and 1")
	}
	if !framesMode {
		if guided {
			p = append(p, "-guided-drops only applies with -frames")
		}
		if resume {
			p = append(p, "-resume only applies with -frames")
		}
	}
	return p
}

func errorMessage(message string) bool {
	fmt.Fprintln(os.Stderr, message)
	return false
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func main() {
	// parse and validate arguments
	flag.Parse()
	ok := true
	framesMode := FramesDir != ""
	for _, msg := range flagProblems(framesMode, Grid, Jitter, Deform, GuidedDrops, Resume) {
		ok = errorMessage("ERROR: " + msg)
	}
	if framesMode {
		if FramesOut == "" {
			ok = errorMessage("ERROR: -out argument required with -frames")
		}
		if Input != "" || len(Outputs) > 0 {
			ok = errorMessage("ERROR: -frames uses -out, not -i/-o")
		}
		if len(Configs) > 1 {
			ok = errorMessage("ERROR: -frames takes a single -n")
		}
		if DropRate < 0 || DropRate > 1 {
			ok = errorMessage("ERROR: -drop-rate must be between 0 and 1")
		}
		if NewShapesPerFrame < -1 {
			ok = errorMessage("ERROR: -new-shapes-per-frame must be >= 0 (or -1 for the default)")
		}
	} else {
		if Input == "" {
			ok = errorMessage("ERROR: input argument required")
		}
		if len(Outputs) == 0 {
			ok = errorMessage("ERROR: output argument required")
		}
	}
	if len(Configs) == 0 {
		ok = errorMessage("ERROR: number argument required")
	}
	if len(Configs) == 1 {
		Configs[0].Mode = Mode
		Configs[0].Alpha = Alpha
		Configs[0].Repeat = Repeat
	}
	for _, config := range Configs {
		if config.Count < 1 {
			ok = errorMessage("ERROR: number argument must be > 0")
		}
	}
	if !ok {
		fmt.Println("Usage: primitive [OPTIONS] -i input -o output -n count")
		fmt.Println("       primitive [OPTIONS] -frames dir -out dir -n count [-new-shapes-per-frame k]")
		flag.PrintDefaults()
		os.Exit(1)
	}

	// set log level
	if V {
		primitive.LogLevel = 1
	}
	if VV {
		primitive.LogLevel = 2
	}

	// determine worker count
	if Workers < 1 {
		Workers = runtime.NumCPU()
	}

	if framesMode {
		check(runFrames(FramesDir, FramesOut, Configs[0].Count, NewShapesPerFrame, DropRate, Resume))
		return
	}

	// read input image
	primitive.Log(1, "reading %s\n", Input)
	input, err := primitive.LoadImage(Input)
	check(err)

	// scale down input image if needed
	size := uint(InputSize)
	if size > 0 {
		input = resize.Thumbnail(size, size, input, resize.Bilinear)
	}

	// determine background color
	var bg primitive.Color
	if Background == "" {
		bg = primitive.MakeColor(primitive.AverageImageColor(input))
	} else {
		bg = primitive.MakeHexColor(Background)
	}

	// run algorithm
	model := primitive.NewModel(input, bg, OutputSize, Workers)
	for _, w := range model.Workers {
		w.StippleGrid = Grid
		w.StippleJitter = Jitter
		w.StippleDeform = Deform
	}
	primitive.Log(1, "%d: t=%.3f, score=%.6f\n", 0, 0.0, model.Score)
	start := time.Now()
	frame := 0
	for j, config := range Configs {
		primitive.Log(1, "count=%d, mode=%d, alpha=%d, repeat=%d\n",
			config.Count, config.Mode, config.Alpha, config.Repeat)

		for i := 0; i < config.Count; i++ {
			frame++

			// find optimal shape and add it to the model
			t := time.Now()
			n := model.Step(primitive.ShapeType(config.Mode), config.Alpha, config.Repeat)
			nps := primitive.NumberString(float64(n) / time.Since(t).Seconds())
			elapsed := time.Since(start).Seconds()
			primitive.Log(1, "%d: t=%.3f, score=%.6f, n=%d, n/s=%s\n", frame, elapsed, model.Score, n, nps)

			// write output image(s)
			for _, output := range Outputs {
				ext := strings.ToLower(filepath.Ext(output))
				if output == "-" {
					ext = ".svg"
				}
				percent := strings.Contains(output, "%")
				saveFrames := percent && ext != ".gif"
				saveFrames = saveFrames && frame%Nth == 0
				last := j == len(Configs)-1 && i == config.Count-1
				if saveFrames || last {
					path := output
					if percent {
						path = fmt.Sprintf(output, frame)
					}
					primitive.Log(1, "writing %s\n", path)
					switch ext {
					default:
						check(fmt.Errorf("unrecognized file extension: %s", ext))
					case ".png":
						check(primitive.SavePNG(path, model.Context.Image()))
					case ".jpg", ".jpeg":
						check(primitive.SaveJPG(path, model.Context.Image(), 95))
					case ".svg":
						check(primitive.SaveFile(path, model.SVG()))
					case ".gif":
						frames := model.Frames(0.001)
						check(primitive.SaveGIFImageMagick(path, frames, 50, 250))
					}
				}
			}
		}
	}
}
