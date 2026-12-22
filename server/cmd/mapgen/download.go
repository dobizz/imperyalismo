package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// download is a file, or a part of one, that never changes.
type download struct {
	name   string // the name in the cache
	url    string
	first  int64 // the first byte wanted
	size   int64 // the number of bytes wanted
	whole  bool  // whether that is the whole file
	sha256 string
}

const (
	naturalEarth = "https://raw.githubusercontent.com/nvkelso/natural-earth-vector/v5.1.2/geojson/"

	landFile    = "ne_50m_land.geojson"
	lakesFile   = "ne_50m_lakes.geojson"
	regionsFile = "ne_10m_geography_regions_polys.geojson"
	reliefFile  = "ETOPO5.DAT"
	climateFile = "koppen_geiger_tif.zip"
	croplands   = "hyde33_cropland_1500.bin"
)

// downloads are the original data sets. README.md lists their authors and licences.
var downloads = []download{
	{
		name: landFile, url: naturalEarth + landFile, size: 1636166, whole: true,
		sha256: "e874b27a51d146452be360cafb3cc50c86001074a67d534113e6534682f9826b",
	},
	{
		name: lakesFile, url: naturalEarth + lakesFile, size: 876018, whole: true,
		sha256: "d350b75978b26fe839b797c2c529b2fb8f47fb3983c03f4964e36d5df9378a52",
	},
	{
		name: regionsFile, url: naturalEarth + regionsFile, size: 5583870, whole: true,
		sha256: "b7b26e50ea917d3696aec87f932def2bf5f890f5770e441d59c162c6f4c92a77",
	},
	{
		name: reliefFile, url: "https://www.ngdc.noaa.gov/mgg/global/relief/ETOPO5/TOPO/ETOPO5/ETOPO5.DAT",
		size: 18662400, whole: true,
		sha256: "471d3dd534144aa9a6551fe3e76320a06a45dade6fd8d45f7d6ad981d59f93c3",
	},
	{
		name: climateFile, url: "https://ndownloader.figshare.com/files/61012822", size: 130618411, whole: true,
		sha256: "bb84453d4541f1a0bc5a804ead83f483c19ce70f16a5197f6d3a7b6a63e65562",
	},
	{
		// The year 1500 is 2.8 MiB in the middle of a file of 427 MiB. See hyde.go.
		name: croplands, url: "https://zenodo.org/api/records/23208896/files/cropland.nc/content",
		first: 44780927, size: 2927233,
		sha256: "f533b5c08a1e8d0f27dea934034aedde9332f84b80beeeb7b7cf2de87a75306f",
	},
}

// fetch returns the content from the cache directory or else from the network. It rejects content
// with the wrong hash.
func (d download) fetch(ctx context.Context, cache string) ([]byte, error) {
	name := filepath.Join(cache, d.name)
	data, err := os.ReadFile(name) //nolint:gosec // The operator chooses the directory.
	switch {
	case err == nil && d.verify(data) == nil:
		return data, nil
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return nil, fmt.Errorf("read cache: %w", err)
	}
	if data, err = d.get(ctx); err != nil {
		return nil, err
	}
	if err := d.verify(data); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(cache, 0o750); err != nil {
		return nil, fmt.Errorf("create cache: %w", err)
	}
	return data, writeFile(name, data)
}

func (d download) get(ctx context.Context) (data []byte, err error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.url, nil)
	if err != nil {
		return nil, fmt.Errorf("make request: %w", err)
	}
	want := http.StatusOK
	if !d.whole {
		want = http.StatusPartialContent
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", d.first, d.first+d.size-1))
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()
	if resp.StatusCode != want {
		return nil, fmt.Errorf("server answered %s, want status %d", resp.Status, want)
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, d.size+1))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	return data, nil
}

func (d download) verify(data []byte) error {
	sum := sha256.Sum256(data)
	if got := fmt.Sprintf("%x", sum); got != d.sha256 {
		return fmt.Errorf("SHA-256 is %s, want %s", got, d.sha256)
	}
	return nil
}
