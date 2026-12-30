/** Finds the innermost element with this whole text, also if some of its words are links. */
export const said = (text: string | RegExp) => (_: string, element: Element | null) => {
  const fits = (one: Element) =>
    typeof text === "string" ? one.textContent === text : text.test(one.textContent);
  return element !== null && fits(element) && ![...element.children].some(fits);
};
