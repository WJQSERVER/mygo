package gpu

import (
	"runtime"
	"testing"
	"weak"

	"github.com/egoist/mygo/internal/scene"
)

// A shorter frame must not keep images through unused shader batches.
func TestShortFrameReleasesShaderImages(t *testing.T) {
	b := &Builder{NoFold: true}
	old := buildImageEffect(b)
	b.Build(&scene.Scene{Width: 100, Height: 100}, nil)
	runtime.GC()
	if old.Value() != nil {
		t.Fatal("a batch outside the new frame retained its image")
	}
	runtime.KeepAlive(b)
}

func buildImageEffect(b *Builder) weak.Pointer[scene.Image] {
	img := scene.NewImageRGBA(512, 512, make([]byte, 512*512*4))
	s := &scene.Scene{Width: 100, Height: 100,
		Ops:     []scene.Op{{Kind: scene.OpEffect, Rect: scene.Rect{W: 80, H: 80}}},
		Effects: []scene.EffectOp{{Effect: &scene.Effect{Shader: &scene.ShaderLayout{}}, Images: [4]*scene.Image{img}}}}
	b.Build(s, func(*scene.Image) uintptr { return 1 })
	return weak.Make(img)
}
