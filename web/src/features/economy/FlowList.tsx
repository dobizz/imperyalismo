import { formatFacts } from "../../i18n";
import type { Flow } from "../../net/gen/imperyalismo/v1/server_pb";
import { formatChange } from "./amounts";
import { describeReason } from "./words";

/** How a stock changed in all. */
export function netOf(flows: readonly Flow[]): bigint {
  return flows.reduce((sum, { gained, lost }) => sum + gained - lost, 0n);
}

/** Says why goods or money came and went in the last minute. */
export function FlowList({ flows }: { flows: readonly Flow[] }) {
  return (
    <ul className="flows">
      {flows.map(({ reason, gained, lost }) => (
        <li key={reason}>
          {describeReason(reason)}{" "}
          {formatFacts(
            [gained > 0n && formatChange(gained), lost > 0n && formatChange(-lost)],
            ", ",
          )}
        </li>
      ))}
    </ul>
  );
}
