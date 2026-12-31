import { Fragment, type ReactNode } from "react";
import { type Args, type MessageKey, pieces } from ".";

/** The values of a text, or all that several texts have if the code chooses between them. */
type AllValues<Key extends MessageKey> = (
  Key extends MessageKey
    ? (values: Args<Key, ReactNode>[0]) => void
    : never
) extends (values: infer Values) => void
  ? Values
  : never;

type Props<Key extends MessageKey> = {
  /** The key of the text. */
  text: Key;
} & (Args<Key, ReactNode> extends [] ? { values?: undefined } : { values: AllValues<Key> });

/** A text with elements in it, such as a link or a strong word, so that each language can put them where they belong. */
export function Rich<Key extends MessageKey>({ text, values }: Props<Key>) {
  return pieces<ReactNode>(text, (values ?? {}) as Record<string, ReactNode>).map((piece, i) => (
    // biome-ignore lint/suspicious/noArrayIndexKey: the pieces of a sentence have only their place.
    <Fragment key={i}>{piece}</Fragment>
  ));
}
