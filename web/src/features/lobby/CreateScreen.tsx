import type { FormEvent } from "react";
import { Link } from "../../app/Link";
import { navigate } from "../../app/usePath";
import { request } from "../../net/api";
import { PremiumLink } from "../store/PremiumLink";
import { type Details, lobbyPage, MATCHES } from "./lobby";
import { PageHeading } from "./PageHeading";
import { useAction } from "./useAction";

const levels = [
  { level: "easy", name: "Easy" },
  { level: "medium", name: "Medium" },
  { level: "hard", name: "Hard" },
  { level: "insane", name: "Insane" },
];

const upTo = (from: number, to: number) =>
  Array.from({ length: to - from + 1 }, (_, i) => from + i);

/** Asks for the settings of a new match. The server decides whether they are possible. */
export function CreateScreen({ playerName }: { playerName: string }) {
  const { busy, problem, refusal, run } = useAction({
    premium_required:
      "Only a premium account can host a match without an end. Choose another length to play for free.",
  });

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    run(async () => {
      const { id } = await request<Details>("POST", MATCHES, {
        name: form.get("name"),
        // An empty choice means a match without an end.
        duration_days: Number(form.get("duration")) || null,
        max_seats: Number(form.get("seats")),
        private: form.get("access") === "private",
        bots: levels.flatMap(({ level }) => Array(Number(form.get(level))).fill(level)),
      });
      navigate(lobbyPage(id));
    });
  }

  return (
    <form onSubmit={submit} className="stack">
      <PageHeading>Create a match</PageHeading>
      <div>
        <label htmlFor="match-name">Name of the match</label>
        <input
          id="match-name"
          name="name"
          autoComplete="off"
          defaultValue={`Match of ${playerName}`}
        />
      </div>
      <div>
        <label htmlFor="duration">Length</label>
        <select id="duration" name="duration" defaultValue="7" aria-describedby="duration-hint">
          <option value="7">7 days</option>
          <option value="14">14 days</option>
          <option value="30">30 days</option>
          <option value="">No end (premium)</option>
        </select>
        <p id="duration-hint" className="hint">
          Every timed match runs from 1500 to 1800. Only a premium account can host a match without
          an end, and anyone can join one.
        </p>
      </div>
      <div>
        <label htmlFor="seats">Seats, with yours and those of bots</label>
        <select id="seats" name="seats" defaultValue="8">
          {upTo(2, 16).map((n) => (
            <option key={n}>{n}</option>
          ))}
        </select>
      </div>
      <fieldset>
        <legend>Who can join</legend>
        <label className="choice">
          <input type="radio" name="access" value="public" defaultChecked /> Everyone
        </label>
        <label className="choice">
          <input type="radio" name="access" value="private" /> Only people with the invite link
        </label>
      </fieldset>
      <fieldset>
        <legend>Bots</legend>
        <div className="row">
          {levels.map(({ level, name }) => (
            <div key={level}>
              <label htmlFor={level}>{name}</label>
              <select id={level} name={level} defaultValue="0">
                {upTo(0, 15).map((n) => (
                  <option key={n}>{n}</option>
                ))}
              </select>
            </div>
          ))}
        </div>
      </fieldset>
      <p role="alert">{problem}</p>
      <PremiumLink after={refusal} />
      <div className="row">
        <button type="submit" className="button" disabled={busy}>
          Create match
        </button>
        <Link to="/">Back to the matches</Link>
      </div>
    </form>
  );
}
