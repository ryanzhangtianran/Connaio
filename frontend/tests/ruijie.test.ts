import test from "node:test";
import assert from "node:assert/strict";
import { ruijieMTUError } from "../src/ruijie.ts";

test("Ruijie MTU accepts a cleared field and whole packet sizes", () => {
  for (const mtu of [undefined, "", "  ", "68", " 1280 ", "1380", "1400", "4096"]) {
    assert.equal(ruijieMTUError(mtu), "", mtu);
  }
  for (const mtu of ["0", "-1", "67", "4097", "1380.5", "1e3", "abc"]) {
    assert.ok(ruijieMTUError(mtu), mtu);
  }
});
