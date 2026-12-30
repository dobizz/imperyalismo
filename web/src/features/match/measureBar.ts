/**
 * A ref callback that keeps the height of the match bar in `--match-bar-height` on the bar itself, where the panels, its
 * children, find it. They begin below the bar, whose height depends on names, counts, the screen and the size of the text.
 */
export function measureBar(bar: HTMLElement) {
  const measure = () =>
    bar.style.setProperty("--match-bar-height", `${bar.getBoundingClientRect().height}px`);
  measure();
  // It reports a change before the browser paints, so the bar and a panel are never seen to overlap.
  const observer = new ResizeObserver(measure);
  observer.observe(bar, { box: "border-box" });
  return () => observer.disconnect();
}
