/**
 * A ref callback that keeps the height of the guide in `--guide-height` on what lies around it, where the panels find it. On
 * a narrow screen the guide is below them, so they end above it, and it never covers what it points at.
 */
export function measureGuide(guide: HTMLElement) {
  const around = guide.parentElement;
  const measure = () =>
    around?.style.setProperty("--guide-height", `${guide.getBoundingClientRect().height}px`);
  measure();
  const observer = new ResizeObserver(measure);
  observer.observe(guide, { box: "border-box" });
  return () => {
    observer.disconnect();
    around?.style.removeProperty("--guide-height");
  };
}
