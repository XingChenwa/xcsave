// Package the verified universal ZIP directly, retaining Unix permissions even
// on a Windows build host. No on-disk symlinks or local app installation.
package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"log"
	"math"
	"os"
	"strings"

	"github.com/leaanthony/dmg/dsstore"
	"github.com/leaanthony/dmg/hfsplus"
	"github.com/leaanthony/dmg/udif"
)

const (
	bundle     = "xcsave.app"
	executable = bundle + "/Contents/MacOS/xcsave"
	icon       = bundle + "/Contents/Resources/icons.icns"
	width      = 540
	height     = 320
	iconY      = 138
)

func bundleTree(z *zip.Reader) (*hfsplus.Entry, error) {
	root := &hfsplus.Entry{Name: bundle, Kind: hfsplus.KindDir}
	seen := map[string]*hfsplus.Entry{strings.ToLower(bundle): root}
	for _, f := range z.File {
		if !fs.ValidPath(f.Name) || !strings.HasPrefix(f.Name, bundle+"/") ||
			strings.ContainsAny(f.Name, "\\:") || !f.Mode().IsRegular() {
			return nil, fmt.Errorf("invalid application entry %q", f.Name)
		}
		parent, key := root, strings.ToLower(bundle)
		parts := strings.Split(f.Name, "/")[1:]
		for i, name := range parts {
			key += "/" + strings.ToLower(name)
			last := i == len(parts)-1
			if old := seen[key]; old != nil {
				if last || old.Kind != hfsplus.KindDir || old.Name != name {
					return nil, fmt.Errorf("conflicting HFS+ name %q", f.Name)
				}
				parent = old
				continue
			}
			entry := &hfsplus.Entry{Name: name, Kind: hfsplus.KindDir}
			if last {
				data, err := fs.ReadFile(z, f.Name)
				if err != nil {
					return nil, err
				}
				entry.Kind, entry.Data, entry.Mode = hfsplus.KindFile, data, uint16(f.Mode().Perm())
			}
			parent.Children = append(parent.Children, entry)
			seen[key], parent = entry, entry
		}
	}
	if f := seen[strings.ToLower(executable)]; f == nil || f.Kind != hfsplus.KindFile || f.Mode != 0755 {
		return nil, fmt.Errorf("missing executable or wrong permissions")
	}
	return root, nil
}

// An unlabelled drag arrow works in both languages. Finder draws the actual
// app icon, localized Applications folder and labels over the background.
func background() ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		shade := uint8(16 * y / height)
		for x := range width {
			dx, dy := float64(x-width/2), math.Abs(float64(y-iconY))
			line := math.Hypot(dx-math.Max(-38, math.Min(38, dx)), dy)
			t := math.Max(0, math.Min(21, (38-dx+dy)/2))
			head := math.Hypot(dx-38+t, dy-t)
			alpha := math.Max(0, math.Min(1, 4-math.Min(line, head)))
			mix := func(a, b uint8) uint8 { return uint8(float64(a)*(1-alpha) + float64(b)*alpha) }
			img.SetRGBA(x, y, color.RGBA{mix(251-shade, 23), mix(253-shade/2, 107), mix(255, 224), 255})
		}
	}
	var b bytes.Buffer
	err := png.Encode(&b, img)
	return b.Bytes(), err
}

func build(source, output string) error {
	z, err := zip.OpenReader(source)
	if err != nil {
		return err
	}
	defer z.Close()
	app, err := bundleTree(&z.Reader)
	if err != nil {
		return err
	}
	icns, err := fs.ReadFile(&z.Reader, icon)
	if err != nil {
		return err
	}
	bg, err := background()
	if err != nil {
		return err
	}
	picture := &hfsplus.Entry{Name: ".background.png", Kind: hfsplus.KindFile, Data: bg}
	vol := &hfsplus.Volume{
		Name: "xcsave", CreatedAt: z.File[0].Modified, RootFinderFlags: 0x0400,
		Children: []*hfsplus.Entry{
			app,
			{Name: "Applications", Kind: hfsplus.KindSymlink, Target: "/Applications"},
			{Name: ".VolumeIcon.icns", Kind: hfsplus.KindFile, Data: icns},
			picture,
		},
	}
	hfsplus.AssignCNIDs(vol)
	stamp := uint32(vol.CreatedAt.Unix() + 2082844800) // HFS+ epoch is 1904.
	store := dsstore.New()
	store.SetWindowSettings(dsstore.WindowSettings{Left: 180, Top: 120, Right: 180 + width, Bottom: 120 + height})
	store.SetViewStyle(dsstore.ViewIcon)
	store.SetBackgroundImage(vol.Name, picture.Name, &dsstore.IconViewOptions{
		IconSize: 112, TextSize: 13, LabelOnBottom: true, ShowIconPreview: true,
	}, &dsstore.AliasFileInfo{
		VolCreationDate: stamp, FileCreationDate: stamp, FileCNID: picture.CNID, ParentCNID: 2,
	})
	store.SetIconPosition(bundle, 124, iconY)
	store.SetIconPosition("Applications", width-124, iconY)
	var buf bytes.Buffer
	if err := store.WriteTo(&buf); err != nil {
		return err
	}
	vol.Children = append(vol.Children, &hfsplus.Entry{Name: ".DS_Store", Kind: hfsplus.KindFile, Data: buf.Bytes()})
	raw, err := hfsplus.Build(vol)
	if err != nil {
		return err
	}
	out, err := os.OpenFile(output, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	if err := udif.Build(out, raw, "whole disk (Apple_HFS : 0)"); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: macos-dmg input.zip output.dmg")
	}
	if err := build(os.Args[1], os.Args[2]); err != nil {
		log.Fatal(err)
	}
}
