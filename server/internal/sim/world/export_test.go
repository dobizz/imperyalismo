package world

// PackState and UnpackState let tests reach the state inside a snapshot.
var (
	PackState   = packState
	UnpackState = unpackState
)

// Damage lists ways to break a world that State must notice when it reads the world back.
var Damage = map[string]func(*World){
	"tile without a province":       func(w *World) { w.tiles[7].Province = 0 },
	"tile of a missing province":    func(w *World) { w.tiles[7].Province = 60_000 },
	"tile of unknown terrain":       func(w *World) { w.tiles[7].Terrain = UnknownTerrain },
	"tile of undefined terrain":     func(w *World) { w.tiles[7].Terrain = TerrainCount },
	"nation not in the content":     func(w *World) { w.nations.rows[0].Key = "atlantis" },
	"nation without a capital":      func(w *World) { w.nations.rows[0].Capital = 0 },
	"province not in the content":   func(w *World) { w.provinces.rows[0].Key = "atlantis" },
	"province of a missing nation":  func(w *World) { w.provinces.rows[0].Owner = 99 },
	"province without its town":     func(w *World) { w.provinces.rows[w.towns.rows[0].Province-1].Town = 9999 },
	"town of a missing province":    func(w *World) { w.towns.rows[0].Province = 60_000 },
	"town west of the map":          func(w *World) { w.towns.rows[0].Hex.col = -1 },
	"unit east of the map":          func(w *World) { w.units.rows[0].Hex.col = Width },
	"unit north of the map":         func(w *World) { w.units.rows[0].Hex.row = -1 },
	"unit south of the map":         func(w *World) { w.units.rows[0].Hex.row = Height },
	"unit of a missing nation":      func(w *World) { w.units.rows[0].Owner = 99 },
	"unit of a missing type":        func(w *World) { w.units.rows[0].Type = "laser" },
	"unit with too much morale":     func(w *World) { w.units.rows[0].Morale = FullMorale + 1 },
	"unit with morale below zero":   func(w *World) { w.units.rows[0].Morale = -1 },
	"unit without an ID":            func(w *World) { w.units.rows[0].ID = 0 },
	"units out of order":            func(w *World) { w.units.rows[1].ID = 1 },
	"deposit of a missing good":     func(w *World) { w.deposits = newTable([]Deposit{{ID: 1, Good: "unobtainium"}}) },
	"unit with an ID not given out": func(w *World) { w.units.last = 1 },
}
