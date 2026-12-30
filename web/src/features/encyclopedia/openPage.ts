import { createContext, use } from "react";
import { navigate } from "../../app/usePath";

/** Opens an address of the encyclopedia. `from` is the link, which gets the focus back. */
export type OpenPage = (path: string, from?: HTMLElement) => void;

/** Over a match a page opens in a dialog. Elsewhere, as by default, it is a page of the game. */
export const OpenPageContext = createContext<OpenPage>((path) => navigate(path));

export const useOpenPage = () => use(OpenPageContext);
