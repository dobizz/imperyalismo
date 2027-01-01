import { type FormEvent, useId, useState } from "react";
import { compareTexts, formatNumber, type Line, t } from "../../i18n";
import {
  MinorFate,
  type MinorNation,
  SolvencyStage,
  SuitorRank,
} from "../../net/gen/imperyalismo/v1/server_pb";
import { formatMoney } from "../economy/amounts";
import { AboutNames } from "../encyclopedia/NameLink";
import { useFallbackFocus } from "../market/shared";
import { War } from "./PeacePage";
import { Causes, type PageProps } from "./shared";
import { isWarWith, relationOf, stateOf } from "./standing";
import { signed } from "./words";

const FATES: Readonly<Record<MinorFate, string>> = {
  [MinorFate.UNSPECIFIED]: "",
  [MinorFate.JOINED_VIEWER]: t("diplomacy.itHasJoinedYourNation"),
  [MinorFate.JOINED_OTHER]: t("diplomacy.itHasJoinedAnotherNation"),
  [MinorFate.GONE]: t("diplomacy.itIsNoMore"),
};

/** Money comes in thousandths, and a subsidy in whole ducats. */
const ducats = (amount: number) => formatMoney(BigInt(amount) * 1000n);

const favourOf = ({ favour }: MinorNation, { catalogue }: PageProps) =>
  catalogue.minor
    ? t("diplomacy.of", { favour, joins: catalogue.minor.joins })
    : formatNumber(favour);

/** How the player stands next to the other nations that court it. */
function rankOf({ rank, favour }: MinorNation): string {
  switch (rank) {
    case SuitorRank.AHEAD:
      return t("diplomacy.youAreAheadNoOtherNation");
    case SuitorRank.BEHIND:
      return t("diplomacy.youAreBehindAnotherNationHas");
    case SuitorRank.EQUAL:
      return favour > 0
        ? t("diplomacy.youAreEqualAnotherNationHas")
        : t("diplomacy.noNationHasItsFavourYet");
    default:
      return "";
  }
}

const describeKind = (nation: string, { eliminated }: PageProps) =>
  eliminated.has(nation)
    ? t("diplomacy.minorNationSinceItsPlayerLost")
    : t("diplomacy.minorNation");

/** The minor nations that the player knows, in a group of their own. */
export function MinorNations(props: PageProps) {
  const { minorNations, nationName, diplomacy } = props;
  const { heading, around } = useFallbackFocus();
  if (minorNations.size === 0) {
    return null;
  }
  const list = [...minorNations.values()].sort((a, b) =>
    compareTexts(nationName(a.nation), nationName(b.nation)),
  );
  return (
    <section aria-label={t("diplomacy.minorNations")} {...around}>
      <h3 ref={heading} tabIndex={-1}>
        {t("diplomacy.minorNations")}
      </h3>
      <p className="hint">{t("diplomacy.noPlayerLeadsTheseTheyJoin")}</p>
      <ul className="entries">
        {list.map((minor) => {
          const { nation, fate, subsidy } = minor;
          const state = stateOf(nation, props);
          return (
            <li key={nation}>
              <button type="button" className="link" onClick={() => diplomacy.setNation(nation)}>
                {nationName(nation)}
              </button>{" "}
              <span className="hint">{describeKind(nation, props)}</span>{" "}
              <AboutNames text={nationName(nation)} />
              {fate !== MinorFate.UNSPECIFIED ? (
                <p>{FATES[fate]}</p>
              ) : (
                <>
                  <p>
                    {t("diplomacy.favour", { favour: favourOf(minor, props) })} {rankOf(minor)}{" "}
                    {subsidy > 0 && t("diplomacy.youPayAnHour", { subsidy: ducats(subsidy) })}
                  </p>
                  {state && <p className={state.threat ? "blocked" : undefined}>{state.words}</p>}
                </>
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
}

/** One minor nation: its favour, the subsidy, war and peace. It signs no treaty but peace, and nobody writes to it. */
export function Minor({ minor, ...props }: PageProps & { minor: MinorNation }) {
  const { nation, fate } = minor;
  const { diplomacy, nationName, relations } = props;
  const { heading, around } = useFallbackFocus();
  const name = nationName(nation);
  const free = fate === MinorFate.UNSPECIFIED;
  const war = isWarWith(nation, props);
  const state = free && stateOf(nation, props);
  const relation = relations.get(nation);
  return (
    <>
      <section aria-label={name} {...around}>
        <h3 ref={heading} tabIndex={-1}>
          {name}
        </h3>
        <p className="hint">{describeKind(nation, props)}</p>
        <div className="row">
          <button type="button" className="button quiet" onClick={() => diplomacy.setNation("")}>
            {t("diplomacy.allNations")}
          </button>
          {free && !war && (
            <button
              type="button"
              className="button danger"
              onClick={() => diplomacy.askWar(nation)}
            >
              {t("diplomacy.declareWar")}
            </button>
          )}
          {free && war && (
            <button
              type="button"
              className="button"
              aria-disabled={diplomacy.proposing}
              onClick={() => diplomacy.proposing || diplomacy.offerPeace(nation)}
            >
              {t("diplomacy.makePeace")}
            </button>
          )}
        </div>
        {!free && <p>{FATES[fate]}</p>}
        {state && <p className={state.threat ? "blocked" : undefined}>{state.words}</p>}
        {free && war && <p className="hint">{t("diplomacy.itAcceptsPeaceAtOnceIf")}</p>}
        {free && relation && (
          <div>
            <p>{t("diplomacy.relation", { relation: relationOf(relation, props) })}</p>
            <Causes
              title={t("diplomacy.whyYourRelationWithIsSo", { name })}
              causes={relation.causes}
            />
          </div>
        )}
      </section>
      {free && war && <War {...props} nation={nation} />}
      {free && <Favour {...props} minor={minor} />}
      {free && !war && <Subsidy {...props} minor={minor} name={name} />}
    </>
  );
}

function Favour({ minor, ...props }: PageProps & { minor: MinorNation }) {
  const { minor: rules } = props.catalogue;
  const against = obstacles(minor, props);
  return (
    <section aria-label={t("diplomacy.favour2")}>
      <h3>{t("diplomacy.favour2")}</h3>
      <p>
        {t("diplomacy.favourForYouInTheLast", {
          favour: favourOf(minor, props),
          change: signed(minor.change),
        })}
      </p>
      <p>{rankOf(minor)}</p>
      {rules && (
        <p className="hint">
          {t("diplomacy.atItJoinsYourNationWith", {
            joins: rules.joins,
            trade: ducats(rules.trade_per_point),
            decay: rules.decay,
            conquest: rules.conquest,
          })}
        </p>
      )}
      {against.length > 0 && (
        <>
          <p className="blocked">{t("diplomacy.itWouldNotJoinYouNow")}</p>
          <ul className="summary" aria-label={t("diplomacy.whyItWouldNotJoinYou")}>
            {against.map(({ key, text }) => (
              <li key={key}>{text}</li>
            ))}
          </ul>
        </>
      )}
    </section>
  );
}

/** What the player can see that keeps a minor nation from joining, whatever its favour is. */
function obstacles({ nation }: MinorNation, props: PageProps): Line[] {
  const { relations, own, economy, catalogue } = props;
  const least = catalogue.minor?.reputation ?? 0;
  return [
    isWarWith(nation, props) && { key: "war", text: t("diplomacy.youAreAtWarWithIt") },
    economy?.finances.stage === SolvencyStage.BANKRUPT && {
      key: "bankrupt",
      text: t("diplomacy.yourNationIsBankrupt"),
    },
    (relations.get(own)?.reputation ?? least) < least && {
      key: "reputation",
      text: t("diplomacy.yourReputationIsBelow", { least }),
    },
    (relations.get(nation)?.relation ?? 0) < 0 && {
      key: "relation",
      text: t("diplomacy.yourRelationWithItIsNegative"),
    },
  ].filter((reason) => reason !== false);
}

function Subsidy({
  minor: { nation, subsidy, unpaid },
  name,
  ...props
}: PageProps & { minor: MinorNation; name: string }) {
  const { diplomacy, catalogue } = props;
  const { minor: rules } = catalogue;
  const id = useId();
  /** As typed. Undefined while the player has changed nothing. */
  const [draft, setDraft] = useState<string>();
  const text = draft ?? String(subsidy || "");
  const right = /^\d{1,6}$/.test(text.trim());
  const wrong = text !== "" && !right;
  const amount = right ? Number(text) : 0;
  const busy = diplomacy.subsidizing;
  const send = async (value: number) => {
    if (!busy && (await diplomacy.subsidize(nation, value))) {
      setDraft((now) => (now === draft ? undefined : now)); // The player may have typed meanwhile.
    }
  };
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (right) {
      send(amount);
    }
  };
  return (
    <section aria-label={t("diplomacy.subsidy")}>
      <h3>{t("diplomacy.subsidy")}</h3>
      <p>
        {subsidy > 0
          ? t("diplomacy.youPayAnHourWhichIs", {
              subsidy: ducats(subsidy),
              daily: ducats(subsidy * 24),
            })
          : t("diplomacy.youPayNothing")}
      </p>
      {unpaid && <p className="blocked">{t("diplomacy.yourLastSubsidyEndedBecauseYou")}</p>}
      <form className="stack" noValidate onSubmit={submit}>
        <div>
          <label htmlFor={id}>{t("diplomacy.ducatsAnHourFor", { name })}</label>
          <input
            id={id}
            inputMode="numeric"
            autoComplete="off"
            value={text}
            aria-invalid={wrong}
            aria-describedby={`${id}-hint`}
            onChange={(event) => setDraft(event.target.value)}
          />
          <p id={`${id}-hint`} className={wrong ? "blocked" : "hint"}>
            {wrong
              ? t("diplomacy.writeAWholeNumberSuchAs")
              : rules &&
                t("diplomacy.everyDucatsBringAPointOf", {
                  subsidy: rules.subsidy_per_point,
                  most: rules.subsidy_maximum,
                })}
          </p>
        </div>
        {amount > 0 && amount !== subsidy && (
          <p>
            {rules && amount <= rules.subsidy_maximum
              ? t("diplomacy.thatCostsADayAndBrings", {
                  amount: ducats(amount * 24),
                  favour: signed(Math.floor(amount / rules.subsidy_per_point)),
                })
              : t("diplomacy.thatCostsADay", { amount: ducats(amount * 24) })}{" "}
            {t("diplomacy.itEndsByItselfIfYou")}
          </p>
        )}
        <div className="row">
          <button type="submit" className="button" aria-disabled={busy || !right}>
            {t("diplomacy.setTheSubsidy")}
          </button>
          {subsidy > 0 && (
            <button
              type="button"
              className="button quiet"
              aria-disabled={busy}
              onClick={() => send(0)}
            >
              {t("diplomacy.stopTheSubsidy")}
            </button>
          )}
          {busy && <span className="hint">{t("diplomacy.sent")}</span>}
        </div>
      </form>
    </section>
  );
}
