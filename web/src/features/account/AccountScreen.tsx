import { type FormEvent, useState } from "react";
import { Link } from "../../app/Link";
import { ApiError, request } from "../../net/api";
import { OwnSanctions } from "../admin/OwnSanctions";
import { STORE } from "../store/store";
import { AlertsForm } from "./AlertsForm";
import type { User } from "./useSession";

const refusals = new Map([
  ["not_confirmed", "Type DELETE in capital letters to confirm."],
  ["not_signed_in", "You are no longer signed in. Reload the page."],
]);

interface Props {
  user: User;
  /** Receives the address that ends the login at the sign-in service. */
  onDeleted: (next: string) => void;
}

/** What the game knows about the player, and how to take it away. */
export function AccountScreen({ user, onDeleted }: Props) {
  return (
    <>
      <h2>Your account</h2>
      <p>
        Name: {user.display_name || "not chosen yet"}
        <br />
        Email: {user.email || "not known"}
      </p>
      <OwnSanctions all />
      <h3>Purchases and subscription</h3>
      <p>
        <Link to={STORE}>See, buy or cancel in the store</Link>
      </p>
      <AlertsForm email={user.email} />
      <h3>Your data</h3>
      <p>Get everything the game stores about you as a JSON file.</p>
      <a className="button quiet" href="/api/account/export" download>
        Download my data
      </a>
      <DeleteForm onDeleted={onDeleted} />
    </>
  );
}

function DeleteForm({ onDeleted }: Pick<Props, "onDeleted">) {
  const [deleting, setDeleting] = useState(false);
  const [problem, setProblem] = useState("");

  async function remove(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const confirm = new FormData(event.currentTarget).get("confirm");
    setDeleting(true);
    setProblem("");
    try {
      const { redirect } = await request<{ redirect: string }>("POST", "/api/account/delete", {
        confirm,
      });
      onDeleted(redirect);
    } catch (error) {
      const code = error instanceof ApiError ? error.code : "";
      setProblem(refusals.get(code) ?? "The account could not be deleted. Please try again.");
      setDeleting(false);
    }
  }

  return (
    <form onSubmit={remove}>
      <h3>Delete your account</h3>
      <p id="delete-effects">
        This removes your name, email, login and everything you unlocked, and signs you out
        everywhere. A bot takes over your nations. Matches of yours that have not started are
        cancelled. This cannot be undone.
      </p>
      <label htmlFor="confirm">Type DELETE to confirm</label>
      <input
        id="confirm"
        name="confirm"
        autoComplete="off"
        spellCheck={false}
        aria-describedby="delete-effects delete-problem"
        aria-invalid={problem !== ""}
      />
      <p id="delete-problem" role="alert">
        {problem}
      </p>
      <button type="submit" className="button danger" disabled={deleting}>
        Delete my account
      </button>
    </form>
  );
}
