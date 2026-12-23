import type { FormEvent } from "react";
import { request } from "../../net/api";
import { type Details, matchApi } from "./lobby";
import { useAction } from "./useAction";
import type { Nation } from "./useNations";

interface Props {
  match: Details;
  nations: Nation[];
  onChange: (match: Details) => void;
}

/** Reserves a nation. Without the entitlement it says so, and that nothing is lost by it. */
export function NationPicker({ match, nations, onChange }: Props) {
  const { busy, problem, run } = useAction({
    premium_required:
      "Reserving a nation is a premium feature, which your account does not have. You still play: you get a random free nation when the match starts.",
  });
  const taken = new Set(match.seats.filter((seat) => !seat.you).map((seat) => seat.nation));
  const own = match.seats.find((seat) => seat.you)?.nation;

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const nation = new FormData(event.currentTarget).get("nation");
    run(async () =>
      onChange(await request<Details>("PUT", `${matchApi(match.id)}/nation`, { nation })),
    );
  }

  return (
    <form onSubmit={submit}>
      <h3>Your nation</h3>
      <p id="nation-hint">
        {own
          ? "Your nation is reserved. You can still change it until the match starts."
          : "You get a random free nation when the match starts. A premium account can reserve one instead. The nations are meant to be equally strong, so this is a matter of taste."}
      </p>
      <label htmlFor="nation">Nation</label>
      <div className="row">
        <select
          id="nation"
          name="nation"
          // A new key applies the default again, once the list or the reservation arrives.
          key={`${own}/${nations.length}`}
          defaultValue={own ?? ""}
          aria-describedby="nation-hint nation-problem"
        >
          <option value="">Choose…</option>
          {nations.map(({ key, name }) => (
            <option key={key} value={key} disabled={taken.has(key)}>
              {taken.has(key) ? `${name}, taken` : name}
            </option>
          ))}
        </select>
        <button type="submit" className="button quiet" disabled={busy}>
          Reserve
        </button>
      </div>
      <p id="nation-problem" role="alert">
        {problem}
      </p>
    </form>
  );
}
