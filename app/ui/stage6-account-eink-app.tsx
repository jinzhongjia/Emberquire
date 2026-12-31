// Stage 6 preview entry: the account/settings page with the E-Ink switch on
// (pure black on white, no shadows, motion off). Run with
// `nsh run ui/stage6-account-eink-app.tsx`.
import { mount } from "nsh";
import { Window } from "nsh/desktop";
import { Stage6Preview } from "./stage6-preview";

mount(() => (
  <Window id="main">
    <Stage6Preview initialPage="account" initialEink={true} />
  </Window>
));
