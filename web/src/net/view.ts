/**
 * What the player knows of a match, built from the views that the server sends. Every function here
 * is pure: it returns a new View and leaves the old one as it was. Parts that did not change are the
 * same objects as before, so whoever draws them can tell by identity what to draw again.
 */
import { MAP_COLUMNS, MAP_ROWS } from "../game/worldMap";
import type { Congress } from "./gen/imperyalismo/v1/congress_pb";
import type { Scoreboard } from "./gen/imperyalismo/v1/score_pb";
import type {
  AnnexedNation,
  Blockade,
  Cargo,
  ContractDelta,
  ContractKey,
  EconomyDelta,
  EliminatedNation,
  EmbassyDelta,
  EspionageDelta,
  Finances,
  Flow,
  Governance,
  HexRun,
  HistoricalEvents,
  MarketDelta,
  MarketPrice,
  MinorNation,
  OccupationDelta,
  Offer,
  OwnOffer,
  ProvinceEconomy,
  Raid,
  Relation,
  Research,
  Contract as SentContract,
  Economy as SentEconomy,
  Embassy as SentEmbassy,
  Espionage as SentEspionage,
  Market as SentMarket,
  Obligations as SentObligations,
  Occupation as SentOccupation,
  PeaceTalks as SentPeaceTalks,
  Siege as SentSiege,
  StandingOrders as SentStandingOrders,
  Technology as SentTechnology,
  Unit as SentUnit,
  Warfare as SentWarfare,
  SiegeDelta,
  Spy,
  SpyMissionTerms,
  SpyReport,
  Stance,
  Stock,
  SupplyReach,
  SupplyStage,
  TechnologyDelta,
  Terrain,
  Town,
  TradePartner,
  Transport,
  Treaty,
  UnitEnd,
  UnitMove,
  UnitOrder,
  UnitTerms,
  UnknownTechnology,
  Vassal,
  Vassalages,
  ViewDelta,
  ViewSnapshot,
} from "./gen/imperyalismo/v1/server_pb";

export interface Hex {
  readonly terrain: Terrain;
  /** The key of the province in the content. */
  readonly province: string;
  /** Visible now. If not, the fields below say what was seen last. */
  readonly visible: boolean;
  /** The tick at which it was last visible, or 0 while it is. */
  readonly lastSeenTick: number;
  /** The key of the nation that owns the province, or empty for none. */
  readonly owner: string;
  /** The key of the nation that occupies the town on this hex, or empty for none. */
  readonly occupier: string;
}

/** A unit that was seen on a hex, which may be gone. Nothing can be asked about it. */
export interface Sighting {
  readonly column: number;
  readonly row: number;
  readonly owner: string;
  readonly type: string;
}

/** The step that a unit is on: the hex that it goes to, and when it left and gets there. */
export interface Step {
  readonly column: number;
  readonly row: number;
  readonly fromTick: number;
  readonly toTick: number;
}

/** What the player's own unit was told to do. */
export type Order = Readonly<Pick<UnitOrder, "kind" | "hexes" | "target">>;

/** A unit that is in view. */
export interface Unit extends Sighting {
  /** Names the unit in commands. */
  readonly id: bigint;
  /** Missing for a unit that stands, or that goes where the player does not see. */
  readonly step?: Step;
  /** The hexes that the player's own unit has still to enter, as indexes. Missing if it has none. */
  readonly route?: readonly number[];
  /** Missing for a unit without an order, and for those of others. */
  readonly order?: Order;
  /** What the player's own unit does by itself. Missing for those of others. */
  readonly stance?: Stance;
  /**
   * What is left of the strength of the player's own unit, in thousandths. Of another unit only how many
   * quarters of its full strength are left, from 1 to 4. Missing for civilians.
   */
  readonly strength?: number;
  /** From 0 to 1000, of the player's own unit. Missing for those of others. */
  readonly morale?: number;
  /** The player's own unit flees and takes no orders until it has rallied. Missing for all others. */
  readonly routed?: boolean;
  /** How short of supply the player's own unit is. Missing for one that is supplied, and for those of others. */
  readonly supply?: SupplyStage;
  /** The ID of the ship that the player's own unit is aboard. Missing on land, and for those of others. */
  readonly aboard?: bigint;
  /** The strength that the player's own unit had when it was new. Missing for civilians, and for those of others. */
  readonly fullStrength?: number;
  /** The player's own unit lacks something else than food, such as gunpowder. Missing if not, and for all others. */
  readonly lacksGoods?: boolean;
}

/** A siege, and whether its progress fades. */
export type Siege = Readonly<SentSiege> & { readonly fading?: boolean };

/** One row of the map by column. A hex that is missing is unexplored. */
export type HexRow = readonly (Hex | undefined)[];

/** What the player's own nation has and does. The server says all of it, also why something waits. */
export interface Economy {
  readonly finances: Readonly<Finances>;
  /** In thousandths, by the key of the good. A good that is missing is not in stock. */
  readonly stock: ReadonlyMap<string, bigint>;
  /** What moved in the last minute, by good and reason, see {@link flowKey}. */
  readonly flows: ReadonlyMap<string, Readonly<Flow>>;
  /** By key. */
  readonly provinces: ReadonlyMap<string, Readonly<ProvinceEconomy>>;
  /** What the nation can carry to its capital, and what it carried in the last minute. */
  readonly transport?: Readonly<Transport> | undefined;
  /** How the nation copes with its provinces: its load and capacity, and what follows from them. */
  readonly governance?: Readonly<Governance> | undefined;
  /** What each type of unit takes that the nation would recruit now. */
  readonly unitTerms: readonly Readonly<UnitTerms>[];
}

/** What the player may know of the world market. */
export interface Market {
  /** The offers of others that the player's nation may take part in, by ID. */
  readonly offers: ReadonlyMap<bigint, Readonly<Offer>>;
  /** Those of the player's nation, by ID. */
  readonly ownOffers: ReadonlyMap<bigint, Readonly<OwnOffer>>;
  /** What the nation has bought and not received yet, by good, partner and arrival. */
  readonly cargo: ReadonlyMap<string, Readonly<Cargo>>;
  /** How trade with every other nation stands, by its key. */
  readonly partners: ReadonlyMap<string, Readonly<TradePartner>>;
  /** By good and hour. */
  readonly prices: ReadonlyMap<string, Readonly<MarketPrice>>;
  /** The latest shipments that the nation lost to a fleet or captured, by number, oldest first. */
  readonly raids: ReadonlyMap<number, Readonly<Raid>>;
}

/** What the player's own nation knows and researches. Technologies are named by their keys. */
export interface Technology {
  readonly known: ReadonlySet<string>;
  /** The research queue, first things first. */
  readonly queue: readonly Readonly<Research>[];
  /** What each technology that the nation does not know would cost it now, also those in the queue. */
  readonly unknown: ReadonlyMap<string, Readonly<UnknownTechnology>>;
  /** How long any technology takes, in minutes of work. */
  readonly needed: number;
}

/** The spies of the player's own nation. Nothing here is about those of others. */
export interface Espionage {
  /** By ID. */
  readonly spies: ReadonlyMap<number, Readonly<Spy>>;
  /** The latest reports by number, oldest first. */
  readonly reports: ReadonlyMap<number, Readonly<SpyReport>>;
  /** What each mission abroad takes. */
  readonly missions: readonly Readonly<SpyMissionTerms>[];
  /** What a new spy costs, in thousandths of a ducat. */
  readonly recruitPrice: bigint;
  readonly mostSpies: number;
}

export interface View {
  readonly tick: number;
  /** The key of the player's nation. */
  readonly nation: string;
  /** All rows of the map, from north to south. */
  readonly hexes: readonly HexRow[];
  /** The hexes with a town, as indexes: row times the width of the map, plus column. */
  readonly towns: ReadonlySet<number>;
  /** By ID. */
  readonly units: ReadonlyMap<bigint, Unit>;
  /** By the index of the hex. */
  readonly lastSeen: ReadonlyMap<number, readonly Sighting[]>;
  /** Null if the server sends none. */
  readonly economy: Economy | null;
  /** The same. */
  readonly market: Market | null;
  /** The same. */
  readonly technology: Technology | null;
  /** The same. */
  readonly espionage: Espionage | null;
  /** Rough figures about the hosts of the player's embassies, by the key of the nation. */
  readonly embassies: ReadonlyMap<string, Readonly<SentEmbassy>>;
  /** The subsidies and loans of the player that are not paid, by contractKey. */
  readonly contracts: ReadonlyMap<string, Readonly<SentContract>>;
  /** The sieges of towns that the player's nation holds, and its own of others, see {@link siegeKey}. */
  readonly sieges: ReadonlyMap<string, Siege>;
  /**
   * The blockades of the ports of the player's nation, and its own of others. Of these it is not known whether there is
   * a port at all.
   */
  readonly blockades: readonly Readonly<Blockade>[];
  /**
   * All wars, and the player's truces and the nations against which it has a cause for war. Null if
   * there is none of these.
   */
  readonly warfare: Readonly<SentWarfare> | null;
  /** The occupations that the player's nation takes part in, by province. */
  readonly occupations: ReadonlyMap<string, Readonly<SentOccupation>>;
  /** The reserves and rules of the player's own nation, as sent. Null if the server sends none. */
  readonly standingOrders: Readonly<SentStandingOrders> | null;
  /** Where the supply of the player's own nation reaches, as sent. Null if the server sends none. */
  readonly supplyReach: Readonly<SupplyReach> | null;
  /**
   * The pacts of the player's nation, the notices of war that it has given and received, and the open calls to
   * war. Null if there is none of these.
   */
  readonly obligations: Readonly<SentObligations> | null;
  /**
   * What both sides have achieved in each war of the player's nation, and the peace conferences on it and on its
   * enemies. Null without a war.
   */
  readonly peaceTalks: Readonly<SentPeaceTalks> | null;
  /**
   * How every nation of the match stands, by its key and with the player's own among them: its relation with the
   * player's nation, and its reputation. Empty if the server sends none.
   */
  readonly relations: ReadonlyMap<string, Readonly<Relation>>;
  /**
   * The nations that no player has, as far as the player knows them, by their keys: what favour they have for the
   * player's nation, and what became of them. None ever goes.
   */
  readonly minorNations: ReadonlyMap<string, Readonly<MinorNation>>;
  /** Who is whose vassal, by the key of the vassal. It is public. */
  readonly vassals: ReadonlyMap<string, Readonly<Vassal>>;
  /** The nations that agreed to become a part of another, by their keys. It is public, and none ever goes. */
  readonly annexed: ReadonlyMap<string, Readonly<AnnexedNation>>;
  /**
   * The nations that have lost the game, by their keys. It is public, how they lost is not, and none ever goes. One that
   * had land left is among the minor nations now.
   */
  readonly eliminated: ReadonlyMap<string, Readonly<EliminatedNation>>;
  /**
   * The Congress: its proposals, its vote and what it decided, with the vote and the claims of the player's nation. Null if
   * the server sends none.
   */
  readonly congress: Readonly<Congress> | null;
  /** How the nations did some hours ago, in bands. Null in the first hours of a match. */
  readonly scoreboard: Readonly<Scoreboard> | null;
  /** The events of history that the player's nation knows of, and those that wait for its answer. Null if there are none. */
  readonly historicalEvents: Readonly<HistoricalEvents> | null;
  /** The treaties and open proposals of the player's nation, by the other nation and number. */
  readonly treaties: readonly Readonly<Treaty>[];
  /**
   * Whom units of the player struck in the last round of combat, by the ID of the unit. It is of the last message alone, so
   * the next view has others or none. Both units are in the view. One that struck may be missing, and the server does not
   * say so.
   */
  readonly strikes: ReadonlyMap<bigint, bigint>;
  /** How units of the player went that are gone since the view before, by their IDs. It is of the last message alone too. */
  readonly lostUnits: ReadonlyMap<bigint, UnitEnd>;
}

/** A view that cannot be applied, so what the client has is not what the server thinks. */
export class ViewError extends Error {}

const HEXES = MAP_COLUMNS * MAP_ROWS;
/** The same object each time, because most messages have none. */
const NOTHING: ReadonlyMap<bigint, never> = new Map<bigint, never>();
const EMPTY_ROW: HexRow = new Array<Hex | undefined>(MAP_COLUMNS).fill(undefined);

export function fromSnapshot(snapshot: ViewSnapshot): View {
  const draft = new Draft({
    tick: snapshot.tick,
    nation: snapshot.nation,
    hexes: new Array<HexRow>(MAP_ROWS).fill(EMPTY_ROW),
    towns: new Set(),
    units: new Map(),
    lastSeen: new Map(),
    economy: snapshot.economy ? newEconomy(snapshot.economy) : null,
    market: snapshot.market ? newMarket(snapshot.market) : null,
    technology: snapshot.technology ? newTechnology(snapshot.technology) : null,
    espionage: snapshot.espionage ? newEspionage(snapshot.espionage) : null,
    embassies: new Map(snapshot.embassies.map((embassy) => [embassy.nation, embassy])),
    contracts: new Map(snapshot.contracts.map((contract) => [contractKey(contract), contract])),
    sieges: new Map(snapshot.sieges.map((siege) => [siegeKey(siege), siege])),
    blockades: snapshot.blockades?.blockades ?? [],
    warfare: snapshot.warfare ?? null,
    occupations: new Map(snapshot.occupations.map((entry) => [entry.province, entry])),
    standingOrders: snapshot.standingOrders ?? null,
    supplyReach: snapshot.supplyReach ?? null,
    obligations: snapshot.obligations ?? null,
    peaceTalks: snapshot.peaceTalks ?? null,
    relations: new Map(snapshot.relations.map((relation) => [relation.nation, relation])),
    minorNations: new Map(snapshot.minorNations.map((minor) => [minor.nation, minor])),
    ...newVassalages(snapshot.vassalages),
    eliminated: new Map(snapshot.eliminated.map((one) => [one.nation, one])),
    congress: snapshot.congress ?? null,
    scoreboard: snapshot.scoreboard ?? null,
    historicalEvents: snapshot.historicalEvents ?? null,
    treaties: snapshot.treaties?.treaties ?? [],
    // A snapshot says what is, not what happened.
    ...{ strikes: NOTHING, lostUnits: NOTHING },
  });
  draft.addHexes(snapshot.hexes);
  draft.addTowns(snapshot.towns);
  draft.addUnits(snapshot.units);
  draft.addSightings(snapshot.lastSeenUnits);
  return draft.view;
}

/**
 * Returns the view after a delta, which must follow the one that made `view`. The order is that of
 * the server: changed hexes, new ones, removed units, moved ones, added ones.
 */
export function applyDelta(view: View, delta: ViewDelta): View {
  const draft = new Draft({ ...view, tick: delta.tick });
  for (const change of delta.changedHexes) {
    const { stretches, visible, lastSeenTick, owner, occupier } = change;
    if (stretches.length % 2 !== 0) {
      throw new ViewError("a stretch without a length");
    }
    let index = 0;
    for (let i = 0; i < stretches.length; i += 2) {
      index += stretches[i] as number;
      const end = index + (stretches[i + 1] as number);
      if (end > HEXES) {
        throw new ViewError("a stretch beyond the map");
      }
      for (; index < end; index++) {
        draft.changeHex(index, {
          visible,
          lastSeenTick,
          ...(owner !== undefined && { owner }),
          ...(occupier !== undefined && { occupier }),
        });
      }
    }
  }
  draft.addHexes(delta.newHexes);
  draft.addTowns(delta.newTowns);
  draft.addSightings(delta.lastSeenUnits);
  for (const id of delta.removedUnits) {
    draft.removeUnit(id);
  }
  for (const move of delta.movedUnits) {
    draft.moveUnit(move);
  }
  draft.addUnits(delta.units);
  if (delta.economy) {
    draft.view.economy = changeEconomy(view.economy, delta.economy);
  }
  if (delta.market) {
    draft.view.market = changeMarket(view.market, delta.market);
  }
  if (delta.technology) {
    draft.view.technology = changeTechnology(view.technology, delta.technology);
  }
  if (delta.espionage) {
    draft.view.espionage = changeEspionage(view.espionage, delta.espionage);
  }
  if (delta.embassies) {
    draft.view.embassies = changeEmbassies(view.embassies, delta.embassies);
  }
  if (delta.contracts) {
    draft.view.contracts = changeContracts(view.contracts, delta.contracts);
  }
  draft.view.sieges = changeSieges(view.sieges, delta.sieges);
  if (delta.blockades) {
    draft.view.blockades = delta.blockades.blockades; // It replaces the part.
  }
  if (delta.warfare) {
    draft.view.warfare = newWarfare(delta.warfare);
  }
  if (delta.occupations) {
    draft.view.occupations = changeOccupations(view.occupations, delta.occupations);
  }
  if (delta.standingOrders) {
    draft.view.standingOrders = delta.standingOrders; // It replaces the part.
  }
  if (delta.supplyReach) {
    draft.view.supplyReach = delta.supplyReach; // The same.
  }
  if (delta.obligations) {
    draft.view.obligations = newObligations(delta.obligations);
  }
  if (delta.peaceTalks) {
    // The same as for the wars. There are no conferences without points.
    draft.view.peaceTalks = delta.peaceTalks.points.length > 0 ? delta.peaceTalks : null;
  }
  draft.view.relations = changeMap(
    view.relations,
    delta.relations.map((relation) => [relation.nation, relation]),
  );
  draft.view.minorNations = changeMap(
    view.minorNations,
    delta.minorNations.map((minor) => [minor.nation, minor]),
  );
  draft.view.eliminated = changeMap(
    view.eliminated,
    delta.eliminated.map((one) => [one.nation, one]),
  );
  if (delta.vassalages) {
    Object.assign(draft.view, newVassalages(delta.vassalages)); // It replaces the part.
  }
  if (delta.scoreboard) {
    draft.view.scoreboard = delta.scoreboard; // It replaces the part.
  }
  if (delta.historicalEvents) {
    draft.view.historicalEvents = delta.historicalEvents; // It replaces the part.
  }
  if (delta.congress) {
    draft.view.congress = delta.congress; // It replaces the part.
  }
  if (delta.treaties) {
    draft.view.treaties = delta.treaties.treaties; // It replaces the part.
  }
  draft.view.strikes =
    delta.strikes.length > 0
      ? new Map(delta.strikes.map(({ unit, target }) => [unit, target]))
      : NOTHING;
  draft.view.lostUnits =
    delta.lostUnits.length > 0
      ? new Map(delta.lostUnits.map(({ unit, reason }) => [unit, reason]))
      : NOTHING;
  return draft.view;
}

/** Names a flow among those of a nation. */
export function flowKey({ good, reason }: Pick<Flow, "good" | "reason">): string {
  return `${reason} ${good}`;
}

/** Names a siege among those in a view. */
export function siegeKey({ province, besieger }: Pick<SentSiege, "province" | "besieger">): string {
  return `${province} ${besieger}`;
}

function newEconomy(sent: SentEconomy): Economy {
  const { finances, stock, flows, provinces, transport, governance, unitTerms } = sent;
  if (!finances) {
    throw new ViewError("an economy without finances");
  }
  return {
    finances,
    transport,
    governance,
    unitTerms,
    stock: new Map(stock.map(({ good, amount }) => [good, amount])),
    flows: new Map(flows.map((flow) => [flowKey(flow), flow])),
    provinces: new Map(provinces.map((province) => [province.province, province])),
  };
}

function changeEconomy(old: Economy | null, delta: EconomyDelta): Economy {
  if (!old) {
    throw new ViewError("a change of an economy that is not there");
  }
  return {
    finances: delta.finances ?? old.finances,
    transport: delta.transport ?? old.transport,
    governance: delta.governance ?? old.governance,
    unitTerms: delta.unitTerms.length > 0 ? delta.unitTerms : old.unitTerms,
    stock: changeMap(
      old.stock,
      delta.stock.map(({ good, amount }: Stock) => [good, amount || undefined]),
    ),
    flows: changeMap(
      old.flows,
      delta.flows.map((flow) => [flowKey(flow), flow.gained || flow.lost ? flow : undefined]),
    ),
    provinces: changeMap(old.provinces, [
      ...delta.lostProvinces.map((key): [string, undefined] => [key, undefined]),
      ...delta.provinces.map((province): [string, ProvinceEconomy] => [
        province.province,
        province,
      ]),
    ]),
  };
}

const cargoKey = ({ good, partner, arrivalTick }: Cargo) => `${arrivalTick} ${good} ${partner}`;
const priceKey = ({ good, hourTick }: MarketPrice) => `${hourTick} ${good}`;

function newMarket({ offers, ownOffers, cargo, partners, prices, raids }: SentMarket): Market {
  return {
    offers: new Map(offers.map((offer) => [offer.id, offer])),
    ownOffers: new Map(ownOffers.map((offer) => [offer.id, offer])),
    cargo: new Map(cargo.map((load) => [cargoKey(load), load])),
    partners: new Map(partners.map((partner) => [partner.nation, partner])),
    prices: new Map(prices.map((price) => [priceKey(price), price])),
    raids: new Map(raids.map((raid) => [raid.number, raid])),
  };
}

function changeMarket(old: Market | null, delta: MarketDelta): Market {
  if (!old) {
    throw new ViewError("a change of a market that is not there");
  }
  const own = delta.removedOffers.filter((id) => old.ownOffers.has(id));
  const others = delta.removedOffers.filter((id) => !old.ownOffers.has(id));
  return {
    offers: changeMap(old.offers, [
      ...others.map((id): [bigint, undefined] => [id, undefined]),
      ...delta.offers.map((offer): [bigint, Offer] => [offer.id, offer]),
    ]),
    ownOffers: changeMap(old.ownOffers, [
      ...own.map((id): [bigint, undefined] => [id, undefined]),
      ...delta.ownOffers.map((offer): [bigint, OwnOffer] => [offer.id, offer]),
    ]),
    cargo: changeMap(
      old.cargo,
      delta.cargo.map((load) => [cargoKey(load), load.amount ? load : undefined]),
    ),
    partners: changeMap(
      old.partners,
      delta.partners.map((partner) => [partner.nation, partner]),
    ),
    prices: changeMap(
      old.prices,
      delta.prices.map((price) => [priceKey(price), price.quantity ? price : undefined]),
    ),
    raids: changeMap(old.raids, [
      ...delta.removedRaids.map((number): [number, undefined] => [number, undefined]),
      ...delta.raids.map((raid): [number, Raid] => [raid.number, raid]),
    ]),
  };
}

function newTechnology({ known, queue, unknown, needed }: SentTechnology): Technology {
  return {
    known: new Set(known),
    queue,
    unknown: new Map(unknown.map((technology) => [technology.technology, technology])),
    needed,
  };
}

function changeTechnology(old: Technology | null, delta: TechnologyDelta): Technology {
  if (!old) {
    throw new ViewError("a change of technology that is not there");
  }
  const { learned, queue, unknown } = delta;
  return {
    ...old,
    known: learned.length ? new Set([...old.known, ...learned]) : old.known,
    queue: queue?.entries ?? old.queue,
    unknown: changeMap(old.unknown, [
      ...learned.map((key): [string, undefined] => [key, undefined]),
      ...unknown.map((technology): [string, UnknownTechnology] => [
        technology.technology,
        technology,
      ]),
    ]),
  };
}

function newEspionage(sent: SentEspionage): Espionage {
  const { spies, reports, missions, recruitPrice, mostSpies } = sent;
  return {
    spies: new Map(spies.map((spy) => [spy.id, spy])),
    reports: new Map(reports.map((report) => [report.number, report])),
    missions,
    recruitPrice,
    mostSpies,
  };
}

function changeEspionage(old: Espionage | null, delta: EspionageDelta): Espionage {
  if (!old) {
    throw new ViewError("a change of espionage that is not there");
  }
  return {
    ...old,
    spies: changeMap(old.spies, [
      ...delta.removedSpies.map((id): [number, undefined] => [id, undefined]),
      ...delta.spies.map((spy): [number, Spy] => [spy.id, spy]),
    ]),
    reports: changeMap(old.reports, [
      ...delta.removedReports.map((number): [number, undefined] => [number, undefined]),
      ...delta.reports.map((report): [number, SpyReport] => [report.number, report]),
    ]),
  };
}

function changeEmbassies(old: View["embassies"], delta: EmbassyDelta): View["embassies"] {
  return changeMap(old, [
    ...delta.removed.map((nation): [string, undefined] => [nation, undefined]),
    ...delta.embassies.map((embassy): [string, SentEmbassy] => [embassy.nation, embassy]),
  ]);
}

/** Names a subsidy or loan among those of a nation. */
export function contractKey({ nation, number, term }: Omit<ContractKey, "$typeName">): string {
  return `${nation} ${number} ${term}`;
}

function changeContracts(old: View["contracts"], delta: ContractDelta): View["contracts"] {
  return changeMap(old, [
    ...delta.removed.map((key): [string, undefined] => [contractKey(key), undefined]),
    ...delta.contracts.map((contract): [string, SentContract] => [contractKey(contract), contract]),
  ]);
}

/** A siege without a change stands still, so it does not fade any more. */
function changeSieges(old: View["sieges"], delta: SiegeDelta | undefined): View["sieges"] {
  const { removed = [], sieges = [] } = delta ?? {};
  const named = new Set([...removed, ...sieges].map(siegeKey));
  const still = [...old].filter(([key, { fading }]) => fading && !named.has(key));
  return changeMap(old, [
    ...still.map(([key, siege]): [string, Siege] => [key, { ...siege, fading: false }]),
    ...removed.map((siege): [string, undefined] => [siegeKey(siege), undefined]),
    ...sieges.map((siege): [string, Siege] => {
      const key = siegeKey(siege);
      const fading = siege.progress < (old.get(key)?.progress ?? 0);
      return [key, fading ? { ...siege, fading } : siege];
    }),
  ]);
}

/** A delta carries all of it, and an empty one says that nothing is left. */
function newVassalages(sent?: Vassalages): Pick<View, "vassals" | "annexed"> {
  return {
    vassals: new Map(sent?.vassals.map((one) => [one.nation, one])),
    annexed: new Map(sent?.annexed.map((one) => [one.nation, one])),
  };
}

function newWarfare(sent: SentWarfare): View["warfare"] {
  return sent.wars.length + sent.truces.length + sent.causes.length > 0 ? sent : null;
}

/** The same for pacts, notices and calls. */
function newObligations(sent: SentObligations): View["obligations"] {
  return sent.pacts.length + sent.notices.length + sent.calls.length > 0 ? sent : null;
}

function changeOccupations(old: View["occupations"], delta: OccupationDelta): View["occupations"] {
  return changeMap(old, [
    ...delta.removed.map((province): [string, undefined] => [province, undefined]),
    ...delta.occupations.map((entry): [string, SentOccupation] => [entry.province, entry]),
  ]);
}

/** Returns a map with some entries replaced or, if they have no value, taken out. */
function changeMap<Key, Value>(
  old: ReadonlyMap<Key, Value>,
  changes: readonly (readonly [Key, Value | undefined])[],
): ReadonlyMap<Key, Value> {
  if (changes.length === 0) {
    return old;
  }
  const next = new Map(old);
  for (const [key, value] of changes) {
    if (value !== undefined) {
      next.set(key, value);
    } else if (!next.delete(key)) {
      throw new ViewError(`${key} is taken out of a list that does not have it`);
    }
  }
  return next;
}

/** A view being built. It copies each part before the first change to it. */
class Draft {
  readonly view: { -readonly [Key in keyof View]: View[Key] };
  #rows?: HexRow[];
  readonly #ownRows = new Set<number>();
  #towns?: Set<number>;
  #units?: Map<bigint, Unit>;
  #lastSeen?: Map<number, readonly Sighting[]>;

  constructor(view: View) {
    this.view = { ...view };
  }

  #row(row: number): (Hex | undefined)[] {
    if (!this.#rows) {
      this.#rows = [...this.view.hexes];
      this.view.hexes = this.#rows;
    }
    if (!this.#ownRows.has(row)) {
      this.#ownRows.add(row);
      this.#rows[row] = [...(this.#rows[row] as HexRow)];
    }
    return this.#rows[row] as (Hex | undefined)[];
  }

  #knownIndex(column: number, row: number): number {
    if (column >= MAP_COLUMNS || !this.view.hexes[row]?.[column]) {
      throw new ViewError(`column ${column}, row ${row} is not a known hex`);
    }
    return row * MAP_COLUMNS + column;
  }

  addHexes(runs: readonly HexRun[]) {
    for (const run of runs) {
      const { column, row, province, visible, lastSeenTick, owner, occupier } = run;
      if (row >= MAP_ROWS || column + run.terrain.length > MAP_COLUMNS) {
        throw new ViewError("a run of hexes beyond the map");
      }
      const hexes = this.#row(row);
      run.terrain.forEach((terrain, i) => {
        if (hexes[column + i]) {
          throw new ViewError(`column ${column + i}, row ${row} is new twice`);
        }
        hexes[column + i] = { terrain, province, visible, lastSeenTick, owner, occupier };
      });
    }
  }

  /** Changes a known hex, which also takes away what was last seen on it. */
  changeHex(index: number, change: Partial<Hex>) {
    const row = Math.floor(index / MAP_COLUMNS);
    const column = index % MAP_COLUMNS;
    const old = this.view.hexes[row]?.[column];
    if (!old) {
      throw new ViewError(`column ${column}, row ${row} changes but is unexplored`);
    }
    this.#row(row)[column] = { ...old, ...change };
    if (this.view.lastSeen.has(index)) {
      this.#sightings().delete(index);
    }
  }

  addTowns(towns: readonly Town[]) {
    for (const { column, row } of towns) {
      const index = this.#knownIndex(column, row);
      if (!this.#towns) {
        this.#towns = new Set(this.view.towns);
        this.view.towns = this.#towns;
      }
      this.#towns.add(index);
    }
  }

  #sightings() {
    if (!this.#lastSeen) {
      this.#lastSeen = new Map(this.view.lastSeen);
      this.view.lastSeen = this.#lastSeen;
    }
    return this.#lastSeen;
  }

  addSightings(units: readonly SentUnit[]) {
    for (const { column, row, owner, type } of units) {
      const index = this.#knownIndex(column, row);
      const there = this.view.lastSeen.get(index) ?? [];
      this.#sightings().set(index, [...there, { column, row, owner, type }]);
    }
  }

  #visible() {
    if (!this.#units) {
      this.#units = new Map(this.view.units);
      this.view.units = this.#units;
    }
    return this.#units;
  }

  addUnits(units: readonly SentUnit[]) {
    for (const unit of units) {
      const { id, column, row, owner, type, step, route, order, stance, strength, morale } = unit;
      const { routed, supply, aboard, fullStrength, lacksGoods } = unit;
      this.#knownIndex(column, row);
      this.#visible().set(id, {
        ...{ id, column, row, owner, type },
        ...way(step, route?.hexes),
        ...task(order, stance),
        ...force(strength, morale),
        ...(routed && { routed }),
        ...(supply && { supply }),
        ...carried(aboard),
        ...(fullStrength && { fullStrength }),
        ...(lacksGoods && { lacksGoods }),
      });
    }
  }

  removeUnit(id: bigint) {
    if (!this.#visible().delete(id)) {
      throw new ViewError("a unit that is not in view is removed");
    }
  }

  /**
   * Takes what has changed about a unit. The step is always the one it is on now. A route that is not
   * sent is the one before, without the hex that the unit is on now. An order, stance, strength, morale, rout,
   * supply or ship that is not sent is the one before.
   */
  moveUnit(move: UnitMove) {
    const { id, column, row, step, route, order, stance, strength, morale } = move;
    const unit = this.view.units.get(id);
    if (!unit) {
      throw new ViewError("a unit that is not in view moves");
    }
    const index = this.#knownIndex(column, row);
    const { owner, type } = unit;
    let hexes: readonly number[] | undefined = route?.hexes;
    if (!hexes) {
      hexes = unit.route?.[0] === index ? unit.route.slice(1) : unit.route;
    }
    this.#visible().set(id, {
      ...{ id, column, row, owner, type },
      ...way(step, hexes),
      ...task(order ?? unit.order, stance || unit.stance),
      ...force(strength || unit.strength, morale ?? unit.morale),
      ...((move.routed ?? unit.routed) && { routed: true }),
      ...supplied(move.supply ?? unit.supply),
      ...carried(move.aboard ?? unit.aboard),
      ...full(move.fullStrength || unit.fullStrength),
      ...((move.lacksGoods ?? unit.lacksGoods) && { lacksGoods: true }),
    });
  }
}

/** The ship that a unit is aboard, or nothing for one that is not: the server sends 0 when it lands. */
function carried(aboard: bigint | undefined): Pick<Unit, "aboard"> {
  return aboard ? { aboard } : {};
}

/** The full strength of a unit, or nothing for one that has none. */
function full(fullStrength: number | undefined): Pick<Unit, "fullStrength"> {
  return fullStrength ? { fullStrength } : {};
}

/** The supply stage of a unit, or nothing for one that is supplied. */
function supplied(supply: SupplyStage | undefined): Pick<Unit, "supply"> {
  return supply ? { supply } : {};
}

/** The parts of a unit that are about its way, without those that there is nothing of. */
function way(
  step: Step | undefined,
  route: readonly number[] | undefined,
): Pick<Unit, "step" | "route"> {
  return {
    ...(step && {
      step: {
        column: step.column,
        row: step.row,
        fromTick: step.fromTick,
        toTick: step.toTick,
      },
    }),
    ...(route?.length && { route }),
  };
}

/** The order and the stance of a unit, without those that there is nothing of. */
function task(
  order: Order | undefined,
  stance: Stance | undefined,
): Pick<Unit, "order" | "stance"> {
  return {
    ...(order?.kind && {
      order: { kind: order.kind, hexes: order.hexes, target: order.target },
    }),
    ...(stance && { stance }),
  };
}

/** The strength and morale of a unit, without those that the player does not know. */
function force(
  strength: number | undefined,
  morale: number | undefined,
): Pick<Unit, "strength" | "morale"> {
  return { ...(strength && { strength }), ...(morale !== undefined && { morale }) };
}
