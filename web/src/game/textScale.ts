/** How much larger than usual a player has set the text of the browser, for the text that is drawn on the map. */
export const textScale = (): number =>
  Number.parseFloat(getComputedStyle(document.documentElement).fontSize) / 16 || 1;
