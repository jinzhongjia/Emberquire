// Stage 6 preview entry: the bookmarks tab of the notes drawer.
// Run with `nsh run ui/stage6-bookmarks-app.tsx`.
import { mount } from "nsh";
import { Window } from "nsh/desktop";
import { Stage6Preview } from "./stage6-preview";

mount(() => (
  <Window id="main">
    <Stage6Preview initialPage="notes" initialTab="bookmarks" />
  </Window>
));
