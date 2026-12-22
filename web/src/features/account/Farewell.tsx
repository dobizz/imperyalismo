import { useEffect, useRef } from "react";

/** Shown once after an account is deleted. `next` ends the login at the sign-in service. */
export function Farewell({ next }: { next: string }) {
  const heading = useRef<HTMLHeadingElement>(null);
  // The button that had the focus is gone. This also makes screen readers say what happened.
  useEffect(() => heading.current?.focus(), []);
  return (
    <>
      <h2 ref={heading} tabIndex={-1}>
        Your account is deleted
      </h2>
      <p>
        The sign-in service still knows your login, so you can come back and start a new account.
        Sign out there too if other people use this computer.
      </p>
      <a className="button" href={next}>
        Finish signing out
      </a>
    </>
  );
}
