/** The match of a tutorial, which the server makes and runs. See "Tutorial" in docs/design/gameplay.md. */
import { request } from "../../net/api";
import { type Details, isRefusal, MATCHES, matchApi } from "../lobby/lobby";

/** Starts the tutorial of the player, or returns the one that goes on. */
export const startTutorial = () => request<Details>("POST", `${MATCHES}/tutorial`);

/** Ends a tutorial. It is as good if that has happened already, in another tab or because its time was up. */
export async function endTutorial(id: string) {
  try {
    await request("DELETE", `${matchApi(id)}/seat`);
  } catch (error) {
    if (!["not_found", "match_closed"].some((code) => isRefusal(error, code))) {
      throw error;
    }
  }
}
