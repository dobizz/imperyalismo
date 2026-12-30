/** The same as `jsx-runtime.ts` for the development server and the tests. */
import type { ElementType, Key } from "react";
import * as react from "react/jsx-dev-runtime";
import { linkNames } from "./linkNames";

export type { JSX } from "react";
export { Fragment } from "react/jsx-dev-runtime";

export const jsxDEV = (
  type: ElementType,
  props: Record<string, unknown>,
  key: Key | undefined,
  isStatic: boolean,
  source?: react.JSXSource,
  self?: unknown,
) => react.jsxDEV(type, linkNames(type, props), key, isStatic, source, self);
