// Stage 6 preview entry: the coloured-highlights tab of the notes drawer.
// Run with `nsh run ui/stage6-highlights-app.tsx`.
import { mount } from "nsh";
import { Window } from "nsh/desktop";
import { Stage6Preview } from "./stage6-preview";

mount(() => (
  <Window id="main">
    <Stage6Preview initialPage="notes" initialTab="highlights" />
  </Window>
));
