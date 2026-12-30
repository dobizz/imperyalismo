import { type ReactNode, useEffect, useRef } from "react";
import { useTitle } from "../../app/useTitle";

/**
 * The heading of a page. It takes the focus when the page opens, because the link or button that led
 * here is gone. This also makes screen readers say where the player is.
 */
export function PageHeading({ children }: { children: ReactNode }) {
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => heading.current?.focus(), []);
  useTitle(heading);
  return (
    <h2 ref={heading} tabIndex={-1}>
      {children}
    </h2>
  );
}
