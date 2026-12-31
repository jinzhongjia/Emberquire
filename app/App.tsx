import process from "process";
import { mount } from "nsh";
import { Window } from "nsh/desktop";
import { Library } from "emberquire-native";
import { Bookshelf } from "./ui/Bookshelf";

// The library lives in Rust (`core/`, via `ext/emberquire-native`). Headless
// tests have no data directory and use the in-memory constructor; the real
// hosts persist it in the app's data directory.
const library = process.dataDir ? Library.open(`${process.dataDir}/library.sqlite`) : new Library();

mount(() => (
  <Window id="main" defaultSize={{ width: 1100, height: 760 }}>
    {() => <Bookshelf library={library} />}
  </Window>
));
