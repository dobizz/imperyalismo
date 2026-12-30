import { useEffect, useRef, useSyncExternalStore } from "react";
import type { EventBridge } from "../../game/bridge";
import { t } from "../../i18n";
import type { MatchStore } from "../../net/matchStore";
import type { View } from "../../net/view";
import { useCatalogue } from "../economy/catalogue";
import { foreignProvinces } from "../espionage/provinces";
import { useNations } from "../lobby/useNations";
import { WarDialog } from "../military/WarDialog";
import { Panel, PanelButton } from "../panel/Panel";
import type { Panels } from "../panel/usePanels";
import { type Parts, useParts } from "../panel/useParts";
import { BuilderPage } from "./BuilderPage";
import { CallsPage } from "./CallsPage";
import { CongressPage } from "./CongressPage";
import { MessagesPage } from "./MessagesPage";
import { NationsPage } from "./NationsPage";
import { ProposalsPage } from "./ProposalsPage";
import { StandingsPage } from "./StandingsPage";
import type { PageProps } from "./shared";
import { type Diplomacy, PAGES, useDiplomacy } from "./useDiplomacy";

const NAME = t("diplomacy.diplomacy");

const PARTS = [
  ...(["nation", "relations", "treaties", "contracts", "obligations", "warfare"] as const),
  ...(["embassies", "economy", "technology", "peaceTalks", "occupations", "minorNations"] as const),
  ...(["vassals", "annexed", "eliminated", "congress", "scoreboard"] as const),
] as const;

/** A button that opens relations, treaties, calls to arms and messages over the map. */
export function DiplomacyPanel({
  store,
  bridge,
  panels,
}: {
  store: MatchStore;
  bridge: EventBridge;
  panels: Panels;
}) {
  const parts = useParts(store, PARTS);
  const diplomacy = useDiplomacy(store);
  const button = useRef<HTMLButtonElement>(null);
  if (!parts?.relations.size) {
    return null;
  }
  const open = panels.open === NAME;
  const close = () => {
    diplomacy.forget();
    panels.show("");
    button.current?.focus();
  };
  return (
    <>
      <PanelButton name={NAME} panels={panels} button={button} />
      {open && <Pages {...{ store, bridge, parts, diplomacy, close }} />}
      {/* The answer to an order can come after the panel has closed. */}
      {!open && diplomacy.problem && <span role="alert">{diplomacy.problem}</span>}
    </>
  );
}

function Pages({
  store,
  bridge,
  parts,
  diplomacy,
  close,
}: {
  store: MatchStore;
  bridge: EventBridge;
  parts: Parts<(typeof PARTS)[number]>;
  diplomacy: Diplomacy;
  close: () => void;
}) {
  const { catalogue, ...names } = useCatalogue();
  const { nationName } = useNations();
  const { page, setPage, enemy } = diplomacy;
  useEffect(() => {
    if (!enemy) {
      bridge.emit("inputEnabled", false); // The dialog has given the map its input back.
    }
  }, [bridge, enemy]);
  const provincesOf = (nation: string) =>
    foreignProvinces((store.getState().view as View).hexes, parts.nation)
      .filter(({ owner }) => owner === nation)
      .map(({ province }) => province);
  const props: PageProps = {
    ...{ ...parts, own: parts.nation, catalogue, nationName, diplomacy, provincesOf },
  };
  return (
    <Panel
      {...{ title: NAME, pages: PAGES, page, setPage, close, store, bridge, names }}
      problem={enemy ? "" : diplomacy.problem}
    >
      {page === t("diplomacy.nations") && <NationsPage {...props} />}
      {page === t("diplomacy.proposals") && <ProposalsPage {...props} />}
      {page === t("diplomacy.writeATreaty") && <BuilderPage {...props} />}
      {page === t("diplomacy.calls") && <CallsPage {...props} />}
      {page === t("diplomacy.congress") && <CongressPage {...props} />}
      {page === t("diplomacy.standings") && <StandingsPage {...props} />}
      {page === t("diplomacy.messages") && <MessagesPage {...props} />}
      {enemy && (
        <War
          {...{ store, bridge, diplomacy, enemy }}
          nationName={nationName}
          costs={catalogue.military.war}
        />
      )}
    </Panel>
  );
}

/** The question before a war, which needs all of the view. */
function War({
  store,
  bridge,
  diplomacy,
  enemy,
  nationName,
  costs,
}: {
  store: MatchStore;
  bridge: EventBridge;
  diplomacy: Diplomacy;
  enemy: string;
  nationName: (key: string) => string;
  costs: Parameters<typeof WarDialog>[0]["costs"];
}) {
  const view = useSyncExternalStore(store.subscribe, () => store.getState().view);
  return (
    view && (
      <WarDialog
        {...{ view, bridge, nationName, costs }}
        nation={enemy}
        attacks={false}
        busy={diplomacy.declaring}
        problem={diplomacy.problem}
        declare={diplomacy.declareWar}
        close={() => diplomacy.askWar("")}
      />
    )
  );
}
