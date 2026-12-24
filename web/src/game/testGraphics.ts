/** A stand-in for the graphics of Phaser that records what is drawn, for tests. */
export interface Drawn {
  readonly call: string;
  readonly args: readonly unknown[];
}

export function fakeGraphics() {
  const drawn: Drawn[] = [];
  const graphics: object = new Proxy(
    {},
    {
      get:
        (_, call: string) =>
        (...args: unknown[]) => {
          if (call === "clear") {
            drawn.length = 0;
          }
          drawn.push({ call, args });
          return graphics;
        },
    },
  );
  /** The arguments of each call of one kind since the last clear. */
  const calls = (call: string) => drawn.filter((one) => one.call === call).map(({ args }) => args);
  return { graphics, drawn, calls };
}
