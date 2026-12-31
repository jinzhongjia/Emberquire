// Stage 6 preview entry (notes / highlights / bookmarks panel first; the top
// bar switches to the AI inspector and the account/settings page). Mounted by
// `nsh test ui/stage6.test.tsx`, `nsh run ui/stage6-app.tsx` for screenshots.
import { mount } from "nsh";
import { Window } from "nsh/desktop";
import { Stage6Preview } from "./stage6-preview";

mount(() => (
  <Window id="main">
    <Stage6Preview initialPage="notes" />
  </Window>
));
