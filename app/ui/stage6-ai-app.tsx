// Stage 6 preview entry: the AI reading-assistant inspector with citation
// jump, next to the mock reading surface. Run with `nsh run ui/stage6-ai-app.tsx`.
import { mount } from "nsh";
import { Window } from "nsh/desktop";
import { Stage6Preview } from "./stage6-preview";

mount(() => (
  <Window id="main">
    <Stage6Preview initialPage="ai" initialConversationId="conv-1" />
  </Window>
));
