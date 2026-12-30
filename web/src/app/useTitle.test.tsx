import { fireEvent, render, screen } from "@testing-library/react";
import { expect, test } from "vitest";
import { mark } from "../features/encyclopedia/names";
import { PageHeading } from "../features/lobby/PageHeading";
import { SkipLink } from "./SkipLink";

const Both = ({ panel }: { panel?: string }) => (
  <>
    <PageHeading>First match</PageHeading>
    {panel && <PageHeading>{panel}</PageHeading>}
  </>
);

test("the document is named after the heading on the screen, and after the one before when that goes", () => {
  document.title = "Imperyalismo";
  const { rerender, unmount } = render(<Both />);
  expect(document.title).toBe("First match – Imperyalismo");
  rerender(<Both panel={mark("good", "tea", "Tea")} />);
  expect(document.title).toBe("Tea – Imperyalismo");
  rerender(<Both />);
  expect(document.title).toBe("First match – Imperyalismo");
  unmount();
  expect(document.title).toBe("Imperyalismo");
});

test("the first link leads past the menu", () => {
  render(
    <>
      <SkipLink />
      <main id="content" tabIndex={-1}>
        Here
      </main>
    </>,
  );
  fireEvent.click(screen.getByRole("link", { name: "Skip to the content" }));
  expect(document.activeElement).toBe(screen.getByRole("main"));
  expect(window.location.hash).toBe("");
});
