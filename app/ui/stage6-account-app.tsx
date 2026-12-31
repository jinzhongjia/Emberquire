// Stage 6 preview entry: the account / sync / E2EE / theme / fonts / language
// settings page. Run with `nsh run ui/stage6-account-app.tsx`.
import { mount } from "nsh";
import { Window } from "nsh/desktop";
import { Stage6Preview } from "./stage6-preview";

mount(() => (
  <Window id="main">
    <Stage6Preview initialPage="account" />
  </Window>
));
