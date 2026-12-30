/** The JSX runtime of React, but names become links. `vite.config.ts` and `tsconfig.json` choose it for all of the client. */
import type { ElementType, Key } from "react";
import * as react from "react/jsx-runtime";
import { linkNames } from "./linkNames";

export type { JSX } from "react";
export { Fragment } from "react/jsx-runtime";

export const jsx = (type: ElementType, props: Record<string, unknown>, key?: Key) =>
  react.jsx(type, linkNames(type, props), key);

export const jsxs = (type: ElementType, props: Record<string, unknown>, key?: Key) =>
  react.jsxs(type, linkNames(type, props), key);
