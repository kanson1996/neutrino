package i18n

import "testing"

func TestDictionaryKeyParity(t *testing.T) {
	for key := range enMessages {
		if _, ok := zhMessages[key]; !ok {
			t.Errorf("key %q exists in en but not zh", key)
		}
	}
	for key := range zhMessages {
		if _, ok := enMessages[key]; !ok {
			t.Errorf("key %q exists in zh but not en", key)
		}
	}
}

func TestT(t *testing.T) {
	cases := []struct {
		name string
		lang string
		key  string
		args []any
		want string
	}{
		{name: "english", lang: EN, key: "hub.err.wrong_password", want: "wrong password"},
		{name: "english full tag", lang: "en-US", key: "hub.err.wrong_password", want: "wrong password"},
		{name: "chinese", lang: ZH, key: "hub.err.wrong_password", want: "密码错误"},
		{name: "chinese region tag", lang: "zh-CN", key: "hub.err.wrong_password", want: "密码错误"},
		{name: "empty falls back to english", lang: "", key: "hub.err.wrong_password", want: "wrong password"},
		{name: "unknown lang falls back to english", lang: "fr", key: "hub.err.wrong_password", want: "wrong password"},
		{name: "interpolation en", lang: EN, key: "hub.update.up_to_date", args: []any{"v1.2.3"}, want: "already up to date at v1.2.3"},
		{name: "interpolation zh", lang: ZH, key: "hub.update.up_to_date", args: []any{"v1.2.3"}, want: "已经是最新版本 v1.2.3"},
		{name: "missing key returns key", lang: EN, key: "no.such.key", want: "no.such.key"},
		{name: "missing key zh returns key", lang: ZH, key: "no.such.key", want: "no.such.key"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := T(tc.lang, tc.key, tc.args...); got != tc.want {
				t.Fatalf("T(%q, %q) = %q, want %q", tc.lang, tc.key, got, tc.want)
			}
		})
	}
}

func TestTFallsBackToEnglishWhenChineseMissing(t *testing.T) {
	const key = "test.only_english"
	// Simulate a key that only exists in English by temporarily editing the
	// package dictionaries; restored on cleanup.
	enMessages[key] = "english only"
	delete(zhMessages, key)
	t.Cleanup(func() {
		delete(enMessages, key)
	})
	if got := T(ZH, key); got != "english only" {
		t.Fatalf("T(zh, %q) = %q, want English fallback", key, got)
	}
}

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"":      "",
		"  ":    "",
		"zh":    ZH,
		"zh-CN": ZH,
		"zh_CN": ZH,
		"ZH":    ZH,
		"en":    EN,
		"en-US": EN,
		"fr":    EN,
		"ja-JP": EN,
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFromEnv(t *testing.T) {
	clearEnv := func(t *testing.T) {
		for _, name := range []string{"NEUTRINO_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
			t.Setenv(name, "")
		}
	}

	t.Run("defaults to english", func(t *testing.T) {
		clearEnv(t)
		if got := FromEnv(); got != EN {
			t.Fatalf("FromEnv() = %q, want %q", got, EN)
		}
	})

	t.Run("LANG zh", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("LANG", "zh_CN.UTF-8")
		if got := FromEnv(); got != ZH {
			t.Fatalf("FromEnv() = %q, want %q", got, ZH)
		}
	})

	t.Run("NEUTRINO_LANG wins over LANG", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("LANG", "zh_CN.UTF-8")
		t.Setenv("NEUTRINO_LANG", "en")
		if got := FromEnv(); got != EN {
			t.Fatalf("FromEnv() = %q, want %q", got, EN)
		}
	})

	t.Run("LC_ALL wins over LC_MESSAGES and LANG", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("LANG", "en_US.UTF-8")
		t.Setenv("LC_MESSAGES", "en_US.UTF-8")
		t.Setenv("LC_ALL", "zh_CN.UTF-8")
		if got := FromEnv(); got != ZH {
			t.Fatalf("FromEnv() = %q, want %q", got, ZH)
		}
	})

	t.Run("LC_MESSAGES wins over LANG", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("LANG", "en_US.UTF-8")
		t.Setenv("LC_MESSAGES", "zh_CN.UTF-8")
		if got := FromEnv(); got != ZH {
			t.Fatalf("FromEnv() = %q, want %q", got, ZH)
		}
	})

	t.Run("unknown locale is english", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("LANG", "fr_FR.UTF-8")
		if got := FromEnv(); got != EN {
			t.Fatalf("FromEnv() = %q, want %q", got, EN)
		}
	})
}
