import { mount, signal, Text, View } from "nsh";
import { Window } from "nsh/desktop";
import { Library } from "emberquire-native";
import { Bookshelf } from "./ui/Bookshelf";

// The library lives in Rust (`core/`, via `ext/emberquire-native`).
const library = new Library();

mount(() => (
  <Window id="main">
    {() => <Bookshelf library={library} />}
  </Window>
));
