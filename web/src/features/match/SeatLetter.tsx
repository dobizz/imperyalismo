import { createContext, type ReactNode, useContext, useMemo } from "react";
import { seatLetter } from "../../game/heraldry";
import { t } from "../../i18n";
import type { Details } from "../lobby/lobby";

const Seats = createContext<ReadonlyMap<string, number>>(new Map());

/** Tells the letters below it which nation has which seat. */
export function SeatLetters({
  seats,
  children,
}: {
  seats: Details["seats"] | undefined;
  children: ReactNode;
}) {
  const numbers = useMemo(
    () => new Map(seats?.flatMap(({ nation, seat_no }) => (nation ? [[nation, seat_no]] : []))),
    [seats],
  );
  return <Seats value={numbers}>{children}</Seats>;
}

/** The letter that the map writes on what a nation has. The colour there says the same, but not to everybody. */
export function SeatLetter({ nation }: { nation: string }) {
  const letter = seatLetter(useContext(Seats).get(nation) ?? 0);
  if (!letter) {
    return null;
  }
  const words = t("map.seat", { letter });
  return (
    <>
      <span className="seat" role="img" aria-label={words} title={words}>
        {letter}
      </span>{" "}
    </>
  );
}
