/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from "vitest";

import { viewportFilter } from "./viewportFilter";

// jsdom has no layout: each element declares its top with data-top (height 20).
function layout(html: string) {
  document.body.innerHTML = html;
  vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(
    function (this: Element) {
      const top = Number((this as HTMLElement).dataset.top ?? 0);
      return new DOMRect(0, top, 100, 20);
    },
  );
}

const byId = (id: string) => document.getElementById(id) as HTMLElement;

afterEach(() => {
  vi.restoreAllMocks();
  document.body.innerHTML = "";
});

describe("viewportFilter", () => {
  it("keeps an off-screen element but not its content", () => {
    layout(`
      <div id="shown"><div id="shown-child">a</div></div>
      <div id="below" data-top="5000"><div id="below-child" data-top="5000">b</div></div>`);
    const keep = viewportFilter(document.body);

    expect(keep(byId("shown-child").firstChild as Node)).toBe(true);
    expect(keep(byId("below"))).toBe(true);
    expect(keep(byId("below-child"))).toBe(false);
  });

  it("keeps the content of an off-screen element that has something on screen", () => {
    layout(`
      <div id="outer" data-top="5000">
        <div id="fixed" data-top="10"><span id="label">menu</span></div>
      </div>`);
    const keep = viewportFilter(document.body);

    expect(keep(byId("fixed"))).toBe(true);
    expect(keep(byId("label"))).toBe(true);
  });

  it("keeps the content that gives an element its size", () => {
    layout(`
      <span id="inline" style="display: inline" data-top="-500">text</span>
      <table style="display: table"><tbody style="display: table-row-group" data-top="5000">
        <tr id="row" style="display: table-row" data-top="5000">
          <td id="cell" style="display: table-cell" data-top="5000">
            <div id="in-cell" data-top="5000"><b id="deep" data-top="5000">c</b></div>
          </td>
        </tr>
      </tbody></table>`);
    const keep = viewportFilter(document.body);

    expect(keep(byId("inline").firstChild as Node)).toBe(true);
    expect(keep(byId("cell"))).toBe(true);
    expect(keep(byId("in-cell"))).toBe(true);
    expect(keep(byId("deep"))).toBe(false);
  });
});
