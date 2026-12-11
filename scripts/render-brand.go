package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"io"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo/ui"
	"github.com/tc-hib/winres"
	"golang.org/x/image/draw"
)

// Called by build.sh from the repository root, on the build host.
func main() {
	if len(os.Args) == 3 && os.Args[1] == "verify-windows" {
		f, err := os.Open(os.Args[2])
		check(err)
		defer f.Close()
		set, err := winres.LoadFromEXE(f)
		check(err)
		_, err = set.GetIcon(winres.ID(1))
		check(err)
		return
	}
	data, err := os.ReadFile("internal/desktop/brand/logo.svg")
	check(err)
	mark, err := ui.ParseSVG(data)
	check(err)
	drawMark := func(size int) image.Image { return mark.Image(size, size, color.Black) }
	if custom := os.Getenv("MAJSOUL_LOCAL_ICON"); custom != "" {
		f, err := os.Open(custom)
		check(err)
		defer f.Close()
		info, err := f.Stat()
		check(err)
		if !info.Mode().IsRegular() || info.Size() > 8<<20 {
			log.Fatal("expected a PNG under 8 MiB")
		}
		cfg, err := png.DecodeConfig(io.LimitReader(f, 8<<20))
		check(err)
		if cfg.Width != cfg.Height || cfg.Width < 128 || cfg.Width > 2048 {
			log.Fatal("expected a square 128–2048 px PNG")
		}
		_, err = f.Seek(0, 0)
		check(err)
		src, err := png.Decode(io.LimitReader(f, 8<<20))
		check(err)
		drawMark = func(size int) image.Image {
			dst := image.NewRGBA(image.Rect(0, 0, size, size))
			draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
			return dst
		}
	}
	raster := func(size int) []byte {
		var b bytes.Buffer
		check(png.Encode(&b, drawMark(size)))
		return b.Bytes()
	}
	const resources = "dist/雀魂助手.app/Contents/Resources"
	check(os.MkdirAll(resources, 0755))
	var mac bytes.Buffer
	for _, item := range []struct {
		id   string
		size int
	}{{"icp4", 16}, {"icp5", 32}, {"icp6", 64}, {"ic07", 128}, {"ic08", 256}, {"ic09", 512}, {"ic10", 1024}} {
		p := raster(item.size)
		mac.WriteString(item.id)
		check(binary.Write(&mac, binary.BigEndian, uint32(len(p)+8)))
		mac.Write(p)
	}
	var file bytes.Buffer
	file.WriteString("icns")
	check(binary.Write(&file, binary.BigEndian, uint32(mac.Len()+8)))
	file.Write(mac.Bytes())
	check(os.WriteFile(filepath.Join(resources, "MajsoulAssistant.icns"), file.Bytes(), 0644))
	check(os.WriteFile("dist/majsoul-assistant.png", raster(256), 0644))
	var pictures []image.Image
	for _, size := range []int{16, 24, 32, 48, 64, 128, 256} {
		pictures = append(pictures, drawMark(size))
	}
	icon, err := winres.NewIconFromImages(pictures)
	check(err)
	var set winres.ResourceSet
	check(set.SetIcon(winres.ID(1), icon))
	var object bytes.Buffer
	check(set.WriteObject(&object, winres.ArchAMD64))
	check(os.WriteFile("dist/brand_windows_amd64.syso", object.Bytes(), 0644))
}

func check(e error) {
	if e != nil {
		log.Fatal(e)
	}
}
