/** Stands in for the browser's, which jsdom does not have. The test says when something has another size. */
export class FakeResizeObserver implements ResizeObserver {
  static all = new Set<FakeResizeObserver>();
  readonly #changed: () => void;
  constructor(changed: ResizeObserverCallback) {
    this.#changed = () => changed([], this);
  }
  observe() {
    FakeResizeObserver.all.add(this);
  }
  unobserve() {
    this.disconnect();
  }
  disconnect() {
    FakeResizeObserver.all.delete(this);
  }
  static change() {
    for (const observer of FakeResizeObserver.all) {
      observer.#changed();
    }
  }
}
