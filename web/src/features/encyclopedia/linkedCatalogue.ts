import type { Catalogue } from "../economy/catalogue";
import { type Kind, mark } from "./names";

/** The same catalogue, whose names of goods, technologies and events open their pages. */
export function linkedCatalogue(catalogue: Catalogue): Catalogue {
  const { good, knowledge, history } = catalogue;
  const marked =
    (kind: Kind, name: (key: string) => string, exists: (key: string) => boolean) =>
    (key: string) =>
      exists(key) ? mark(kind, key, name(key)) : name(key);
  const goods = new Set(catalogue.goods);
  const techs = new Map(
    [...knowledge.techs].map(([key, tech]) => [
      key,
      { ...tech, name: mark("technology", key, tech.name) },
    ]),
  );
  return {
    ...catalogue,
    good: marked("good", good, (key) => goods.has(key)),
    knowledge: {
      ...knowledge,
      techs,
      tech: (key) => techs.get(key)?.name ?? knowledge.tech(key),
    },
    history: {
      ...history,
      event: marked("event", history.event, (key) => history.info(key) !== undefined),
    },
  };
}
