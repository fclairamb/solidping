// html-to-image clones every node it is given and copies some 700 computed
// properties to each, although only the viewport ends up in the picture. On a
// long page (a dashboard with many checks) that is thousands of invisible nodes
// and several seconds of frozen UI: 4.8 s for 2,300 nodes on a fast laptop,
// 0.3 s once they are left out.
//
// An element outside the viewport, with nothing inside it in the viewport, is
// still cloned (it keeps its computed size, so nothing around it moves) but its
// content is not.
export function viewportFilter(root: HTMLElement): (node: Node) => boolean {
  const keepContent = new Set<Node>();
  const width = window.innerWidth;
  const height = window.innerHeight;

  // Returns whether something of the element can be seen.
  function visit(element: Element): boolean {
    let seenInside = false;
    for (const child of element.children) {
      if (visit(child)) seenInside = true;
    }

    const display = getComputedStyle(element).display;
    const rect = element.getBoundingClientRect();
    const seen =
      seenInside ||
      // No box of its own: its text is wherever the parent puts it.
      display === "contents" ||
      // No area means nothing to see: all that a hidden subtree reports.
      ((rect.width > 0 || rect.height > 0) &&
        rect.right >= 0 &&
        rect.bottom >= 0 &&
        rect.left <= width &&
        rect.top <= height);

    if (
      seen ||
      // Inline boxes (inline, inline-block, inline-flex...) sit on the text
      // baseline, which comes from their content: emptied, they grow the line.
      display.startsWith("inline") ||
      // A table also sizes rows and columns from what its cells hold: emptied
      // cells grew the rows, and a scrollbar showed up in the picture.
      display.startsWith("table") ||
      !(element instanceof HTMLElement)
    ) {
      keepContent.add(element);
    }

    return seen;
  }

  visit(root);
  keepContent.add(root);

  return (node) =>
    node === root || (node.parentNode !== null && keepContent.has(node.parentNode));
}
