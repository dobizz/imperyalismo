import type { FormEvent } from "react";
import { navigate } from "../../app/usePath";
import { joinWith } from "./invite";
import { lobbyPage } from "./lobby";
import { useAction } from "./useAction";

/** Joins a match with an invite link or code. */
export function JoinForm() {
  const { busy, problem, run } = useAction();
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const text = String(new FormData(event.currentTarget).get("invite"));
    run(async () => {
      const { id } = await joinWith(text);
      navigate(lobbyPage(id));
    });
  }
  return (
    <form onSubmit={submit}>
      <label htmlFor="invite">Invite link or code</label>
      <div className="row">
        <input
          id="invite"
          name="invite"
          autoComplete="off"
          spellCheck={false}
          aria-describedby="invite-problem"
          aria-invalid={problem !== ""}
        />
        <button type="submit" className="button quiet" disabled={busy}>
          Join with invite
        </button>
      </div>
      <p id="invite-problem" role="alert">
        {problem}
      </p>
    </form>
  );
}
