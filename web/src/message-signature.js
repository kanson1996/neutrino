// messageSignature fingerprints a transcript page for the 2s poll loop.
//
// Claude streams an assistant reply by growing the text of an existing block,
// so the number of messages, blocks and the message id all stay the same while
// content changes. Include the text length and a cheap hash of the last block
// so that in-place growth still repaints the chat.
export function messageSignature(messages) {
  if (!messages || messages.length === 0) return "0";
  let blocks = 0;
  let textLen = 0;
  for (const m of messages) {
    const list = m.blocks || [];
    blocks += list.length;
    for (const b of list) textLen += blockText(b).length;
  }
  const last = messages[messages.length - 1];
  const lastBlocks = last.blocks || [];
  const tail = lastBlocks.length ? blockText(lastBlocks[lastBlocks.length - 1]) : "";
  // FNV-1a over a bounded tail. The length sum already catches growth; the hash
  // catches same-length replacements without walking every block every poll.
  let hash = 0x811c9dc5;
  const start = Math.max(0, tail.length - 1024);
  for (let i = start; i < tail.length; i++) {
    hash ^= tail.charCodeAt(i);
    hash = Math.imul(hash, 0x01000193);
  }
  return messages.length + ":" + blocks + ":" + textLen + ":" +
    (hash >>> 0).toString(36) + ":" + (last.id || "");
}

function blockText(block) {
  if (!block) return "";
  return block.text || block.content || "";
}
