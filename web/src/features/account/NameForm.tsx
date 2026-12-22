import { type FormEvent, useState } from "react";
import { ApiError, request } from "../../net/api";

// The server decides. These texts only explain its answers.
const rules =
  "3 to 24 letters or digits. Single spaces, hyphens and underscores may stand between.";
const refusals = new Map([
  ["name_too_short", "That name is too short."],
  ["name_too_long", "That name is too long."],
  ["name_characters", "That name has a character that is not allowed."],
  ["name_blocked", "That name is not allowed."],
  ["name_taken", "Another player has that name, or one that looks like it."],
  ["not_signed_in", "You are no longer signed in. Reload the page."],
]);

/** Asks a new player for a name. */
export function NameForm({ onSaved }: { onSaved: () => Promise<void> }) {
  const [saving, setSaving] = useState(false);
  const [problem, setProblem] = useState("");

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const name = new FormData(event.currentTarget).get("name");
    setSaving(true);
    setProblem("");
    try {
      await request("PUT", "/api/account/name", { name });
      await onSaved();
    } catch (error) {
      const code = error instanceof ApiError ? error.code : "";
      setProblem(refusals.get(code) ?? "The name could not be saved. Please try again.");
    }
    setSaving(false);
  }

  return (
    <form onSubmit={save}>
      <h2>Choose your name</h2>
      <p>Other players see this name.</p>
      <label htmlFor="name">Name</label>
      <input
        id="name"
        name="name"
        autoComplete="off"
        spellCheck={false}
        aria-describedby="name-rules name-problem"
        aria-invalid={problem !== ""}
      />
      <p id="name-rules" className="hint">
        {rules}
      </p>
      <p id="name-problem" role="alert">
        {problem}
      </p>
      <button type="submit" className="button" disabled={saving}>
        Save name
      </button>
    </form>
  );
}
