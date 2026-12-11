import test from "node:test";
import assert from "node:assert/strict";

import { LANG_KEY, messages, resolveLang, setLang, t } from "../src/i18n.js";

const CJK = /[㐀-䶿一-鿿豈-﫿]/;

function memoryStorage(initial = {}) {
  const data = { ...initial };
  return {
    getItem: (key) => (key in data ? data[key] : null),
    setItem: (key, value) => { data[key] = String(value); },
  };
}

test("en and zh dictionaries have exactly the same keys", () => {
  assert.deepEqual(Object.keys(messages.en).sort(), Object.keys(messages.zh).sort());
});

test("every en value is a non-empty string without CJK characters", () => {
  for (const [key, value] of Object.entries(messages.en)) {
    assert.equal(typeof value, "string", key);
    assert.ok(value.length > 0, key);
    assert.ok(!CJK.test(value), `${key} contains CJK: ${value}`);
  }
});

test("interpolation replaces {name} placeholders", () => {
  setLang("en");
  assert.equal(t("settings.machinesCount", { total: 2, online: 1 }), "2 machines, 1 online");
  setLang("zh");
  assert.equal(t("settings.machinesCount", { total: 2, online: 1 }), "2 台机器，1 台在线");
  assert.equal(t("settings.machinesCount", { total: 2 }), "2 台机器，{online} 台在线");
});

test("missing zh key falls back to en, unknown key falls back to itself", () => {
  setLang("zh");
  const saved = messages.zh["common.retry"];
  try {
    delete messages.zh["common.retry"];
    assert.equal(t("common.retry"), messages.en["common.retry"]);
  } finally {
    messages.zh["common.retry"] = saved;
  }
  assert.equal(t("definitely.not.a.key"), "definitely.not.a.key");
});

test("resolveLang prefers ?lang over storage and navigator", () => {
  assert.equal(resolveLang({
    search: "?lang=zh-TW",
    storage: memoryStorage({ [LANG_KEY]: "en" }),
    navigator: { languages: ["en-US"] },
  }), "zh");
  assert.equal(resolveLang({
    search: "?lang=en",
    storage: memoryStorage({ [LANG_KEY]: "zh" }),
    navigator: { languages: ["zh-CN"] },
  }), "en");
});

test("resolveLang prefers storage over navigator", () => {
  assert.equal(resolveLang({
    search: "",
    storage: memoryStorage({ [LANG_KEY]: "zh" }),
    navigator: { languages: ["en-US"] },
  }), "zh");
});

test("resolveLang falls back to navigator.languages then navigator.language", () => {
  assert.equal(resolveLang({
    search: "",
    storage: memoryStorage(),
    navigator: { languages: ["zh-CN", "en-US"] },
  }), "zh");
  assert.equal(resolveLang({
    search: "",
    storage: null,
    navigator: { languages: ["ja-JP", "zh-CN"] },
  }), "en");
  assert.equal(resolveLang({
    search: "",
    storage: null,
    navigator: { language: "zh-TW" },
  }), "zh");
  assert.equal(resolveLang({
    search: "",
    storage: null,
    navigator: { language: "en-GB" },
  }), "en");
});

test("resolveLang maps zh* to zh and everything else to en", () => {
  for (const tag of ["zh", "zh-CN", "zh-TW", "zh_Hant"]) {
    assert.equal(resolveLang({ search: `?lang=${tag}`, storage: null, navigator: null }), "zh", tag);
  }
  for (const tag of ["en", "en-US", "ja", "fr-FR"]) {
    assert.equal(resolveLang({ search: `?lang=${tag}`, storage: null, navigator: null }), "en", tag);
  }
  assert.equal(resolveLang({ search: "", storage: null, navigator: null }), "en");
});

test("empty ?lang falls through to storage", () => {
  assert.equal(resolveLang({
    search: "?lang=",
    storage: memoryStorage({ [LANG_KEY]: "zh" }),
    navigator: { language: "en-US" },
  }), "zh");
});

test("setLang normalizes and persists the choice", () => {
  const storage = memoryStorage();
  setLang("zh-CN", { storage });
  assert.equal(storage.getItem(LANG_KEY), "zh");
  assert.equal(t("nav.sessions"), "会话");
  setLang("fr", { storage });
  assert.equal(storage.getItem(LANG_KEY), "en");
  assert.equal(t("nav.sessions"), "Sessions");
  setLang("en");
});
