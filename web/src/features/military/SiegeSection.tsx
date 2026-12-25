import { useSyncExternalStore } from "react";
import type { MatchStore } from "../../net/matchStore";
import { useNations } from "../lobby/useNations";
import { type Campaign, campaignsOf, describeCampaign, describeTrend } from "./sieges";

/** How a siege or an occupation stands, with a bar for a siege. */
export function CampaignState({ campaign, name }: { campaign: Campaign; name: string }) {
  return (
    <>
      <span>{describeTrend(campaign)}</span>
      {campaign.done !== undefined && (
        <progress value={campaign.done} max={1} aria-label={`Progress: ${name}`} />
      )}
    </>
  );
}

/** What the page of a province says about sieges of its town and its occupation, if there are any. */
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
    return now && now.sieges.size + now.occupations.size > 0 ? now : null;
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
  return (
    <section aria-label="Siege">
      <h3>Siege</h3>
      <ul className="entries">
        {campaigns.map((campaign) => {
          const name = describeCampaign(campaign, { nation: nationName, province: provinceName });
          return (
            <li key={campaign.key} className={campaign.own ? undefined : "blocked"}>
              <strong>{name}</strong>
              <CampaignState campaign={campaign} name={name} />
              {campaign.trend === "occupied" && !campaign.own && (
                <span>Until it is free again, no work goes on here.</span>
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
}
