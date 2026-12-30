import { useEffect, useRef } from "react";
import { t } from "../../i18n";

/** Shown once after an account is deleted. `next` ends the login at the sign-in service. */
export function Farewell({ next }: { next: string }) {
  const heading = useRef<HTMLHeadingElement>(null);
  // The button that had the focus is gone. This also makes screen readers say what happened.
  useEffect(() => heading.current?.focus(), []);
  return (
    <>
      <h2 ref={heading} tabIndex={-1}>
        {t("account.yourAccountIsDeleted")}
      </h2>
      <p>{t("account.theSignInServiceStillKnows")}</p>
      <a className="button" href={next}>
        {t("account.finishSigningOut")}
      </a>
    </>
  );
}
