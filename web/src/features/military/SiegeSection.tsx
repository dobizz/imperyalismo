import { useSyncExternalStore } from "react";
import { t } from "../../i18n";
import type { MatchStore } from "../../net/matchStore";
import { useNations } from "../lobby/useNations";
import {
  type Campaign,
  campaignsOf,
  describeCampaign,
  describeTrend,
  hasCampaigns,
} from "./sieges";

/** How a siege, an occupation or a blockade stands, with a bar for a siege. */
export function CampaignState({ campaign, name }: { campaign: Campaign; name: string }) {
  return (
    <>
      <span>{describeTrend(campaign)}</span>
      {campaign.done !== undefined && (
        <progress value={campaign.done} max={1} aria-label={t("military.progress", { name })} />
      )}
    </>
  );
}

/** What the page of a province says about sieges of its town, its occupation and blockades, if there are any. */
export function SiegeSection({
  store,
  province,
  provinceName,
}: {
  store: MatchStore;
  province: string;
  provinceName: (key: string) => string;
}) {
  const view = useSyncExternalStore(store.subscribe, () => {
    const now = store.getState().view;
    // Without any, nothing is drawn again when the view changes.
    return now && hasCampaigns(now) ? now : null;
  });
  const campaigns = view ? campaignsOf(view).filter((one) => one.province === province) : [];
  return campaigns.length > 0 ? <Campaigns {...{ campaigns, provinceName }} /> : null;
}

function Campaigns({
  campaigns,
  provinceName,
}: {
  campaigns: readonly Campaign[];
  provinceName: (key: string) => string;
}) {
  const { nationName } = useNations();
  const title = campaigns.every(({ trend }) => trend === "blockaded")
    ? t("military.blockade")
    : t("military.siege");
  return (
    <section aria-label={title}>
      <h3>{title}</h3>
      <ul className="entries">
        {campaigns.map((campaign) => {
          const name = describeCampaign(campaign, { nation: nationName, province: provinceName });
          return (
            <li key={campaign.key} className={campaign.own ? undefined : "blocked"}>
              <strong>{name}</strong>
              <CampaignState campaign={campaign} name={name} />
              {campaign.trend === "occupied" && !campaign.own && (
                <span>{t("military.untilItIsFreeAgainNo")}</span>
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
}
