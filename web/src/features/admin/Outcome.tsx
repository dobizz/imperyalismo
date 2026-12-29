import { useEffect, useRef } from "react";

/** Says what has just happened. It takes the focus, because the button that led here may be gone. */
export function Outcome({ text }: { text: string }) {
  const line = useRef<HTMLParagraphElement>(null);
  useEffect(() => {
    if (text) {
      line.current?.focus();
    }
  }, [text]);
  return (
    <p role="status" ref={line} tabIndex={-1}>
      {text}
    </p>
  );
}
