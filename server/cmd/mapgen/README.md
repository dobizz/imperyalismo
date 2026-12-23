# mapgen

Makes `content/map` from public geographic data and tables of towns and seas. Run `make map` after changing anything in `data`. It also updates the client's copy, `web/public/assets/map/world.json`.

| Command, in `server/` | Effect |
| --- | --- |
| `go run ./cmd/mapgen` | Writes `content/map/land.yaml` and `sea.yaml`. Needs no network. |
| `go run ./cmd/mapgen -png map.png` | Also draws the map, with borders and towns. |
| `go run ./cmd/mapgen layers` | Rebuilds the layers in `data` from the original downloads (about 150 MiB, kept in `.cache`). |

## Input tables

All are CSV files in UTF-8 with a header row. Separate several sources with ` | `.

| File | One row is | Columns |
| --- | --- | --- |
| `towns.csv` | A town and its land province | `key,name,province_name,culture,lon,lat,sources,circa` |
| `seas.csv` | A sea zone and a point in it | `key,name,lon,lat,sources` |
| `overrides.csv` | A hex that the grid gets wrong | `name,lon,lat,terrain,reason,sources` |

The `terrain` of an override is a kind of land, `water`, or `land`, which leaves the kind to the rules below. In `towns.csv`, `circa` is `true` when the position is approximate or the sources do not show that the town existed in 1500 itself. Use overrides for small islands, straits, isthmuses and wetlands, and give the reason. Two overrides on one hex are an error.

## Layers

`data/*.txt` hold what the original data says about each hex: 150 rows of 360 characters. Numbers go from `0` to `9` and on from `a` (10) to `z` (35, or more).

| File | Meaning |
| --- | --- |
| `land.txt` | Tenths of the hex that are land |
| `climate.txt` | Köppen-Geiger class, 1 to 30 in the order of the original legend; `.` is none |
| `relief.txt` | Highest minus lowest point, in units of 100 m |
| `crop.txt` | Percent of the hex that was cropland in 1500 |
| `feature.txt` | `l` large lake, `w` named wetland or delta, `g` named grassland, `.` none |

`download.go` pins the address and SHA-256 of each original.

| Data | Version | Licence |
| --- | --- | --- |
| [Natural Earth](https://www.naturalearthdata.com/): land, lakes, physical regions | 5.1.2 | Public domain |
| [ETOPO5](https://www.ngdc.noaa.gov/mgg/global/etopo5.HTML), NOAA National Geophysical Data Center | 1988 | Public domain (United States government work) |
| [Köppen-Geiger maps](https://www.gloh2o.org/koppen/), 1901–1930, by Beck et al., "High-resolution (1 km) Köppen-Geiger maps for 1901–2099 based on constrained CMIP6 projections", Scientific Data 10, 724 (2023) | figshare 21789074 v2 | [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/) |
| HYDE 3.3 cropland in 1500, by Klein Goldewijk et al., Utrecht University, [doi:10.24416/UU01-94FNH0](https://doi.org/10.24416/UU01-94FNH0), from the [copy on Zenodo](https://zenodo.org/records/23208896) | 3.3, baseline | [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/) |

We changed the data: each hex holds one summary value.

## Terrain rules

A hex is land if at least half of it is. The first rule that fits decides the kind.

| Terrain | Rule |
| --- | --- |
| Mountains | Relief of 1,600 m or more |
| Tundra | Climate ET or EF (also ice sheets) |
| Farmland | 8% or more cropland in 1500, or 2% in a hot desert, where fields cling to rivers |
| Swamp | A named wetland or river delta |
| Hills | Relief of 700 m or more |
| Desert | Climate BWh or BWk |
| Plains | A named grassland, or climate Aw, BSh, BSk or Csa |
| Jungle | Climate Af or Am |
| Forest | Every other climate |

Sea next to land is coast. Other sea is ocean. The Caspian Sea and Lakes Superior, Huron, Michigan and Victoria are sea zones. Every other lake is land, and so is any enclosed water of up to 12 hexes without a sea zone. Larger enclosed water without a zone is an error.

**Approximations.** The climate is that of 1901–1930, not 1500. HYDE is a model, not a survey. Forest means that the climate supports forest, not that trees stood there. Relief within a hex cannot tell a high plateau from a plain. Lakes and coasts are modern.

## Provinces

1. A town on land stays where it is. Then each town on water, in order of the keys, moves to the nearest free land hex, at most 2 hexes away. Two towns on one hex, or no free land, is an error.
2. Provinces grow from their towns over land. Entering a hex costs 10 for plains and farmland, 14 for forest, 18 for hills and tundra, 22 for jungle, desert and swamp, and 34 for mountains. A hex goes to the town that reaches it at the lowest cost, and then to the first key.
3. A landmass without a town joins, as a whole, the province whose town is the fewest hexes away. The first key wins a tie.
4. Sea zones grow the same way over water, at an equal cost for every hex.

## Same result everywhere

Everything is computed with integers: angles are in microdegrees. Floating point is used only to read numbers, with one correctly rounded multiplication each. There is no addition that a compiler could fuse with it, as Go does on arm64 but not on amd64. No result depends on the order of a map. A test generates the map again and compares it with the committed files, so CI repeats the check on amd64.
