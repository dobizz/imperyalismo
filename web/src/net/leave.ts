/** Leaves the game for another address, such as the page that ends a login. */
export function leave(url: string) {
  window.location.assign(url);
}
