import type { ElementType } from "react";
import { jsx } from "react/jsx-runtime";
import { NamedText } from "../NameLink";
import { hasMark, namesIn, plain } from "../names";

type Props = Record<string, unknown>;

/** Elements that cannot hold a link. */
const CLOSED = new Set(["a", "button", "option", "summary", "text", "textarea", "title"]);
/** Of these, the ones whose names need a link beside them. `testNames.ts` checks that they have one. */
const CONTROLS = new Set(["button", "option", "summary"]);

/**
 * Turns marked names in the children of an element into links, and removes the marks from its other properties. An element
 * that cannot hold a link gets the bare names. A component gets everything as it is, because only it knows where it goes.
 */
export function linkNames(type: ElementType, props: Props): Props {
  const isComponent = typeof type === "function" || (typeof type === "object" && type !== null);
  if (isComponent) {
    return props;
  }
  let changed: Props | undefined;
  for (const [name, value] of Object.entries(props)) {
    if (name === "children") {
      // What only screen readers get cannot be seen to have the focus.
      const closed = CLOSED.has(type as string) || props.className === "unseen";
      const found: string[] = [];
      const children = childOf(value, closed, found);
      if (children !== value) {
        changed = { ...props, ...changed, children };
        if (CONTROLS.has(type as string)) {
          changed["data-names"] = found.join(" ");
        }
      }
    } else if (typeof value === "string" && hasMark(value)) {
      changed = { ...props, ...changed, [name]: plain(value) };
    }
  }
  return changed ?? props;
}

function childOf(child: unknown, closed: boolean, found: string[], key?: string): unknown {
  if (typeof child === "string" && hasMark(child)) {
    found.push(...namesIn(child).map(({ page }) => page));
    return closed ? plain(child) : jsx(NamedText, { text: child }, key);
  }
  if (Array.isArray(child)) {
    const children = child.map((one, i) => childOf(one, closed, found, `name ${i}`));
    return children.some((one, i) => one !== child[i]) ? children : child;
  }
  return child;
}
