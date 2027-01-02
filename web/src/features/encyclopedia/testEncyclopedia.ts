/** Content for tests of the encyclopedia. It is invented and says nothing about history. */
import type { SentCatalogue } from "../economy/catalogue";
import type { SentEncyclopedia } from "./data";

const record = { circa: false, explanation: "" };

export const sentCatalogue: SentCatalogue = {
  goods: [
    { key: "timber", name: "Timber" },
    { key: "lumber", name: "Lumber" },
    { key: "tea", name: "Tea" },
    { key: "silver", name: "Silver" },
    { key: "arms", name: "Arms" },
    { key: "paper", name: "Paper" },
    { key: "curio", name: "Curio" },
  ],
  provinces: [
    { key: "timbuktu", name: "Tombouctou (Timbuktu)" },
    { key: "djenne", name: "Djenné" },
  ],
  buildings: [
    {
      key: "sawmill",
      name: "Sawmill",
      cost: [
        { good: "", amount: 150_000 },
        { good: "timber", amount: 10_000 },
      ],
      minutes: 30,
      upkeep: 100,
      work: [
        {
          inputs: [{ good: "timber", amount: 2_000 }],
          outputs: [{ good: "lumber", amount: 1_000 }],
          labour: 1_000,
        },
      ],
    },
  ],
  units: [
    {
      key: "pikemen",
      name: "Pikemen",
      class: "infantry",
      supplies: [{ good: "arms", amount: 50 }],
    },
  ],
  techs: [
    {
      key: "water_saw",
      name: "Water saw",
      branch: "industry",
      year: -300,
      needs: [],
      effects: [{ kind: "output", good: "lumber", percent: 10 }],
      points: 50,
    },
    {
      key: "fine_saw",
      name: "Fine saw",
      branch: "industry",
      year: 1445,
      needs: ["water_saw"],
      effects: [],
      points: 20,
    },
    {
      key: "steam_saw",
      name: "Steam saw",
      branch: "industry",
      year: 1700,
      needs: ["fine_saw"],
      effects: [{ kind: "unlock_unit", unit: "pikemen" }],
      points: 70,
    },
    {
      key: "tales",
      name: "Tales",
      branch: "statecraft",
      year: 1400,
      needs: [],
      effects: [],
      points: 10,
    },
  ],
  events: [
    {
      key: "great_fair",
      name: "The great fair of Potosí",
      text: "Merchants came from afar.",
      sources: ["A ledger, https://example.org/ledger, p. 3"],
      explanation: "The game leaves out the rain.",
      effects: [{ kind: "lose_good", nation: "mali", good: "tea", percent: 10 }],
      choices: [
        { key: "hold", name: "Hold it", effects: [] },
        {
          key: "ban",
          name: "Ban it",
          effects: [{ kind: "relation", nation: "mali", other: "viet", points: -5 }],
        },
      ],
    },
    {
      key: "quiet_year",
      name: "A quiet year",
      text: "Little happened.",
      sources: ["A diary"],
      explanation: "",
      effects: [],
      choices: [],
    },
  ],
  artisan_cost: [{ good: "paper", amount: 1_000 }],
  master_cost: [],
  survey_cost: [],
  survey_minutes: 0,
  capital_move_cost: [],
  capital_move_minutes: 0,
};

const good = {
  ...record,
  text: "",
  sources: [],
  tier: "material",
  deposit: "",
  start: "",
  luxury: false,
  coin_value: 0,
  research: false,
  regions: [],
};
const nation = {
  ...record,
  text: "",
  minor: false,
  culture: "",
  capital: "",
  provinces: [],
  rulers: [],
  head_start: "",
  regional: [],
};

export const sentEncyclopedia: SentEncyclopedia = {
  goods: [
    { ...good, key: "timber", tier: "raw", start: "staple" },
    { ...good, key: "lumber" },
    {
      ...good,
      key: "tea",
      tier: "regional",
      deposit: "visible",
      luxury: true,
      start: "speciality",
      text: "People drank it hot.",
      explanation: "The game knows one tea.",
      regions: [
        { ...record, key: "tea_hills", name: "Wuyi hills", sources: ["A book of tea"] },
        { ...record, key: "tea_coast", name: "A coast", sources: ["B"], explanation: "Too early." },
      ],
    },
    { ...good, key: "silver", tier: "precious", deposit: "hidden", coin_value: 8_000 },
    { ...good, key: "arms", tier: "finished", sources: ["A book of arms"] },
    { ...good, key: "paper", research: true },
    { ...good, key: "curio", tier: "new tier", deposit: "new deposit" },
  ],
  nations: [
    {
      ...nation,
      key: "mali",
      name: "Manden Kurufaba (Mali)",
      sources: ["A chronicle (https://example.org/Mali_(empire))."],
      circa: true,
      explanation: "Its lands were wider.",
      text: "Griots told its past.",
      culture: "upper_mande",
      capital: "timbuktu",
      provinces: ["timbuktu", "djenne"],
      rulers: [
        { name: "Mahmud", title: "Mansa", from: 1481, circa: true },
        { name: "Another", title: "Regent", from: 1490, circa: false },
      ],
      head_start: "fine_saw",
      regional: ["tales"],
      leaning: { kind: "learning", reason: "The ruler paid scholars.", sources: ["Letters"] },
    },
    {
      ...nation,
      key: "viet",
      name: "Đại Việt",
      sources: ["Annals"],
      minor: true,
      rulers: [{ name: "Lê Hiến Tông", title: "Emperor", from: 1497, circa: false }],
    },
  ],
  techs: [
    { ...record, key: "water_saw", sources: ["On saws"], common: true, text: "" },
    {
      ...record,
      key: "fine_saw",
      sources: ["On saws"],
      common: false,
      circa: true,
      text: "It cut thin boards.",
    },
    {
      ...record,
      key: "steam_saw",
      sources: ["On steam"],
      text: "",
      common: false,
      explanation: "Others had it too.",
    },
    { ...record, key: "tales", sources: [], common: false, text: "" },
  ],
  events: [
    {
      key: "great_fair",
      circa: true,
      from: 1545,
      to: 1550,
      actors: ["mali", "viet"],
      default: "hold",
      hours: 12,
      times: 5,
      every_years: 50,
    },
    {
      key: "quiet_year",
      circa: false,
      from: 1600,
      to: 1600,
      actors: ["viet"],
      default: "",
      hours: 0,
      times: 1,
      every_years: 0,
    },
  ],
  topics: [
    {
      ...record,
      key: "great_wrong",
      name: "A great wrong",
      text: "It was done to many.\nThey resisted it.",
      sources: ["Testimonies, https://example.org/testimonies"],
      explanation: "No rule stands for it.",
    },
  ],
  units: [{ key: "pikemen", cost: [{ good: "arms", amount: 1_000 }] }],
};

/** Plays the server. */
export const answerWith = (path: string): unknown =>
  path === "/api/encyclopedia"
    ? sentEncyclopedia
    : path === "/api/catalogue"
      ? sentCatalogue
      : { nations: sentEncyclopedia.nations };
