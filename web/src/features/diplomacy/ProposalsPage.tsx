import { useFallbackFocus } from "../market/shared";
import { treatyKey } from "../military/treatyAlerts";
import type { PageProps } from "./shared";
import { TreatyEntry } from "./TreatyEntry";

/** The open proposals, those that wait for the player first. */
export function ProposalsPage(props: PageProps) {
  const open = props.treaties.filter(({ signed }) => !signed);
  const { proposals_maximum: most } = props.catalogue.diplomacy ?? {};
  const sent = open.filter(({ proposed }) => proposed);
  return (
    <>
      <ProposalList
        {...props}
        title="To you"
        none="Nobody has proposed anything to you."
        treaties={open.filter(({ proposed }) => !proposed)}
      />
      <ProposalList
        {...props}
        title="From you"
        none="You have no open proposals."
        note={most && `${sent.length} of at most ${most}.`}
        treaties={sent}
      />
    </>
  );
}

/** A list of treaties or proposals. */
export function ProposalList({
  title,
  none,
  note,
  ...props
}: PageProps & { title: string; none: string; note?: string | 0 | undefined }) {
  const { heading, around } = useFallbackFocus();
  return (
    <section aria-label={title} {...around}>
      <h3 ref={heading} tabIndex={-1}>
        {title}
      </h3>
      {note && <p className="hint">{note}</p>}
      {props.treaties.length === 0 && <p>{none}</p>}
      <ul className="entries">
        {props.treaties.map((treaty) => (
          <TreatyEntry key={treatyKey(treaty)} {...props} treaty={treaty} />
        ))}
      </ul>
    </section>
  );
}
