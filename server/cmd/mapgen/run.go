package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/dobizz/imperyalismo/server/internal/content"
)

// run executes the command line. Without a subcommand it generates the map from the committed data.
// The subcommand "layers" rebuilds the committed layers from the original downloads.
func run(ctx context.Context, args []string, out io.Writer, sources []download) error {
	layers := len(args) > 0 && args[0] == "layers"
	if layers {
		args = args[1:]
	}
	flags := flag.NewFlagSet("mapgen", flag.ContinueOnError)
	flags.SetOutput(out)
	data := flags.String("data", "cmd/mapgen/data", "directory of the input tables and layers")
	target := flags.String("out", "../content/map", "directory to write the map to")
	image := flags.String("png", "", "also draw the map to this file")
	cache := flags.String("cache", "cmd/mapgen/.cache", "directory for downloads (layers only)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	if layers {
		return rebuildLayers(ctx, sources, *cache, *data, out)
	}
	return generate(*data, *target, *image, out)
}

func rebuildLayers(ctx context.Context, sources []download, cache, data string, out io.Writer) error {
	files := make(map[string][]byte, len(sources))
	for _, d := range sources {
		body, err := d.fetch(ctx, cache)
		if err != nil {
			return fmt.Errorf("fetch %s: %w", d.name, err)
		}
		files[d.name] = body
	}
	l, err := buildLayers(files)
	if err != nil {
		return err
	}
	if err := l.write(data); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "Layers written to", data)
	return err
}

func generate(data, target, image string, out io.Writer) error {
	w, err := buildWorld(data)
	if err != nil {
		return err
	}
	provinces := w.provinces()
	if problems := check(provinces); len(problems) > 0 {
		return fmt.Errorf("the generated map is invalid: %w", errors.Join(problems...))
	}
	var land, sea []content.Province
	hexes := map[string]int{}
	for _, p := range provinces {
		for _, run := range p.Tiles {
			hexes[p.Type] += len(run.Terrain)
		}
		if p.Type == content.ProvinceLand {
			land = append(land, p)
		} else {
			sea = append(sea, p)
		}
	}
	for name, list := range map[string][]content.Province{"land.yaml": land, "sea.yaml": sea} {
		text := encode(list)
		if len(text) > content.MaxFileSize {
			return fmt.Errorf("%s would have %d bytes, more than the limit of %d", name, len(text), content.MaxFileSize)
		}
		if err := writeFile(filepath.Join(target, name), text); err != nil {
			return err
		}
	}
	if image != "" {
		picture, err := w.picture()
		if err != nil {
			return err
		}
		if err := writeFile(image, picture); err != nil {
			return err
		}
	}
	for _, note := range w.notes {
		if _, err := fmt.Fprintln(out, note); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(out, "Wrote %d land provinces (%d hexes) and %d sea zones (%d hexes) to %s\n",
		len(land), hexes[content.ProvinceLand], len(sea), hexes[content.ProvinceSea], target)
	return err
}

func writeFile(name string, data []byte) error {
	if err := os.WriteFile(name, data, 0o644); err != nil { //nolint:gosec // The files are public.
		return fmt.Errorf("write: %w", err)
	}
	return nil
}
