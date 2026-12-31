use serde::{Deserialize, Serialize};
use serde_json::{json, Value};
use std::collections::BTreeMap;

pub const MAX_BYTES: usize = 64 * 1024;
type Result<T> = std::result::Result<T, &'static str>;

#[derive(Deserialize, Serialize)]
#[serde(deny_unknown_fields, rename_all = "camelCase")]
struct Theme {
    schema: u8,
    id: String,
    name: String,
    author: String,
    version: String,
    light: Palette,
    dark: Palette,
    radius: Option<u8>,
    font: Option<String>,
    font_size: Option<u8>,
    #[serde(default)]
    text: BTreeMap<String, BTreeMap<String, String>>,
}

#[derive(Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
struct Palette {
    accent: String,
    bg: Option<String>,
    panel: Option<String>,
    text: Option<String>,
}

fn valid_id(id: &str) -> bool {
    id.len() <= 64
        && id.starts_with(|c: char| c.is_ascii_lowercase())
        && id
            .bytes()
            .all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || b".-_".contains(&c))
}

fn valid_version(version: &str) -> bool {
    version.split('.').count() == 3
        && version.split('.').all(|s| {
            !s.is_empty()
                && s.len() <= 5
                && (s == "0" || !s.starts_with('0'))
                && s.bytes().all(|c| c.is_ascii_digit())
        })
}

fn normalize_label(s: &mut String, max: usize) -> Result<()> {
    if s.chars().any(|c| {
        c.is_control()
            || matches!(c,
            '<' | '>' | '\u{061c}' | '\u{200b}'..='\u{200f}' |
            '\u{2028}'..='\u{202e}' | '\u{2060}'..='\u{206f}' | '\u{feff}')
    }) {
        return Err("text");
    }
    *s = s.trim().to_owned();
    if s.is_empty() || s.chars().count() > max {
        return Err("text");
    }
    Ok(())
}

// Only non-sensitive navigation and workbench labels may be replaced.
// Never accept arbitrary translation IDs, markup, event handlers or CSS.
fn validate_text(theme: &mut Theme) -> Result<()> {
    normalize_label(&mut theme.name, 48)?;
    normalize_label(&mut theme.author, 48)?;
    for (locale, labels) in &mut theme.text {
        if !matches!(locale.as_str(), "zh-CN" | "en") {
            return Err("locale");
        }
        for (key, value) in labels {
            let limit = match key.as_str() {
                "nav.workbench" | "nav.library" | "nav.saves" | "nav.pc" | "nav.community"
                | "nav.devices" | "nav.store" | "nav.themes" | "nav.modules" | "nav.developer"
                | "nav.support" | "nav.settings" | "nav.updates" | "nav.workspace" | "nav.resources" => 24,
                "nav.brand" | "nav.search" => 16,
                "workbench.title"
                | "workbench.devices"
                | "workbench.storage"
                | "workbench.emptyTitle"
                | "workbench.recent"
                | "workbench.games"
                | "workbench.backups"
                | "workbench.quick" => 48,
                "workbench.emptyHint" => 120,
                _ => return Err("key"),
            };
            normalize_label(value, limit)?;
        }
    }
    Ok(())
}

#[derive(Copy, Clone)]
struct Color([u8; 3]);

impl Color {
    fn parse(s: &str) -> Result<Self> {
        if s.len() != 7
            || !s.starts_with('#')
            || !s.as_bytes()[1..].iter().all(u8::is_ascii_hexdigit)
        {
            return Err("color");
        }
        let n = u32::from_str_radix(&s[1..], 16).map_err(|_| "color")?;
        Ok(Self([(n >> 16) as u8, (n >> 8) as u8, n as u8]))
    }

    fn hex(self) -> String {
        let [r, g, b] = self.0;
        format!("#{r:02x}{g:02x}{b:02x}")
    }

    fn mix(self, other: Self, amount: u16) -> Self {
        Color(std::array::from_fn(|i| {
            ((self.0[i] as u16 * (100 - amount) + other.0[i] as u16 * amount + 50) / 100) as u8
        }))
    }

    fn luminance(self) -> f64 {
        let [r, g, b] = self.0.map(|c| {
            let n = f64::from(c) / 255.0;
            if n <= 0.04045 {
                n / 12.92
            } else {
                ((n + 0.055) / 1.055).powf(2.4)
            }
        });
        0.2126 * r + 0.7152 * g + 0.0722 * b
    }

    fn contrast(self, other: Self) -> f64 {
        let (a, b) = (self.luminance(), other.luminance());
        (a.max(b) + 0.05) / (a.min(b) + 0.05)
    }

    fn legible(self, foreground: Self, surfaces: &[Self]) -> String {
        for amount in (0..=100).step_by(5) {
            let candidate = self.mix(foreground, amount);
            if surfaces.iter().all(|&s| candidate.contrast(s) >= 4.5) {
                return candidate.hex();
            }
        }
        foreground.hex()
    }
}

fn palette(value: &mut Palette, dark: bool) -> Result<Value> {
    let (bg, panel, text) = if dark {
        ("#0c1018", "#151b27", "#f4f7fd")
    } else {
        ("#f1f5fb", "#ffffff", "#142034")
    };
    let bg = Color::parse(value.bg.get_or_insert_with(|| bg.into()))?;
    let panel = Color::parse(value.panel.get_or_insert_with(|| panel.into()))?;
    let text = Color::parse(value.text.get_or_insert_with(|| text.into()))?;
    let accent = Color::parse(&value.accent)?;
    let black = Color([0; 3]);
    let white = Color([255; 3]);
    let on_accent = if accent.contrast(black) > accent.contrast(white) {
        black
    } else {
        white
    };
    let soft = panel.mix(accent, if dark { 16 } else { 10 });
    let surfaces = [bg, panel, soft];
    if surfaces
        .iter()
        .any(|&s| (s.luminance() > text.luminance()) == dark || text.contrast(s) < 4.5)
    {
        return Err("contrast");
    }
    let shade = if on_accent.0 == black.0 { white } else { black };
    Ok(json!({
        "--bg": bg.hex(), "--bg-translucent": format!("{}dd", bg.hex()),
        "--panel": panel.hex(), "--panel-2": panel.mix(text, 3).hex(),
        "--panel-3": panel.mix(text, 7).hex(),
        "--sidebar-bg": panel.hex(), "--topbar-bg": panel.hex(),
        "--border": panel.mix(text, 13).hex(), "--border-strong": panel.mix(text, 24).hex(),
        "--text": text.hex(),
        "--text-dim": text.mix(panel, 28).legible(text, &surfaces),
        "--text-faint": text.mix(panel, 44).legible(text, &surfaces),
        "--accent": accent.hex(), "--on-accent": on_accent.hex(),
        "--accent-hover": accent.mix(shade, 10).hex(), "--accent-press": accent.mix(shade, 20).hex(),
        "--accent-text": accent.legible(text, &surfaces),
        "--accent-soft": soft.hex(), "--accent-softer": panel.mix(accent, 5).hex(),
        "--accent-shadow": format!("{}38", accent.hex()), "--ring": format!("{}50", accent.hex()),
    }))
}

pub fn compile(raw: &[u8]) -> Result<String> {
    if raw.len() > MAX_BYTES {
        return Err("size");
    }
    let mut theme: Theme = serde_json::from_slice(raw).map_err(|_| "format")?;
    if theme.schema != 1 {
        return Err("schema");
    }
    if !valid_id(&theme.id) {
        return Err("id");
    }
    if !valid_version(&theme.version) {
        return Err("version");
    }
    validate_text(&mut theme)?;
    let radius = *theme.radius.get_or_insert(10);
    let size = *theme.font_size.get_or_insert(14);
    if radius > 20 || !(12..=16).contains(&size) {
        return Err("metrics");
    }
    let font = match theme.font.get_or_insert_with(|| "system".into()).as_str() {
        "system" => {
            r#""Segoe UI Variable", "Segoe UI", "Microsoft YaHei UI", system-ui, sans-serif"#
        }
        "serif" => r#"Georgia, "Noto Serif SC", "Songti SC", SimSun, serif"#,
        "mono" => r#""Cascadia Mono", Consolas, "Microsoft YaHei UI", monospace"#,
        _ => return Err("font"),
    };
    let common = json!({
        "--radius-sm": format!("{}px", radius / 2),
        "--radius-md": format!("{}px", radius * 4 / 5),
        "--radius-lg": format!("{radius}px"),
        "--radius-xl": format!("{}px", radius * 6 / 5),
        "--font-sans": font, "--font-display": font,
        "--theme-font-size": format!("{size}px"),
        "--theme-font-offset": format!("{}px", i16::from(size) - 14),
    });
    let light = palette(&mut theme.light, false)?;
    let dark = palette(&mut theme.dark, true)?;
    Ok(json!({ "theme": theme, "common": common, "light": light, "dark": dark }).to_string())
}

#[cfg(test)]
mod tests {
    use super::*;

    const SAMPLE: &str = r##"{"schema":1,"id":"test.sample","name":"Test","author":"test","version":"1.0.0",
        "light":{"accent":"#B4284F"},"dark":{"accent":"#FF98AD"}}"##;

    fn check_change(key: &str, value: Value) -> Result<String> {
        let mut input: Value = serde_json::from_str(SAMPLE).unwrap();
        input[key] = value;
        compile(input.to_string().as_bytes())
    }

    #[test]
    fn examples_compile_and_round_trip() {
        let mut preset: Value = serde_json::from_str(include_str!(
            "../../../examples/themes/senren-banka/theme.json"
        )).unwrap();
        preset.as_object_mut().unwrap().remove("visuals");
        for sample in [SAMPLE, &preset.to_string()] {
            let compiled = compile(sample.as_bytes()).unwrap();
            let result: Value = serde_json::from_str(&compiled).unwrap();
            assert_eq!(
                result["dark"]["--accent"],
                result["theme"]["dark"]["accent"]
                    .as_str()
                    .unwrap()
                    .to_lowercase()
            );
            assert_eq!(
                compile(result["theme"].to_string().as_bytes()).unwrap(),
                compiled
            );
        }
    }

    #[test]
    fn minimal_package_gets_default_palette_and_contrasting_colors() {
        let input = br##"{"schema":1,"id":"a","name":"one","author":"me","version":"0.3.0",
            "light":{"accent":"#FFFF00"},"dark":{"accent":"#000022"}}"##;
        let result: Value = serde_json::from_str(&compile(input).unwrap()).unwrap();
        assert_eq!(result["light"]["--on-accent"], "#000000");
        assert_eq!(result["dark"]["--on-accent"], "#ffffff");
        assert_eq!(result["common"]["--theme-font-size"], "14px");
        for mode in ["light", "dark"] {
            let color = |key: &str| Color::parse(result[mode][key].as_str().unwrap()).unwrap();
            assert!(color("--accent-text").contrast(color("--panel")) >= 4.5);
        }
    }

    #[test]
    fn malformed_and_injectable_manifests_are_rejected() {
        assert_eq!(compile(&[0; MAX_BYTES + 1]), Err("size"));
        assert_eq!(compile(&[0xff]), Err("format"));
        assert_eq!(check_change("schema", json!(2)), Err("schema"));
        assert_eq!(check_change("id", json!("../unsafe")), Err("id"));
        assert_eq!(check_change("version", json!("1.0")), Err("version"));
        assert_eq!(check_change("script", json!("anything")), Err("format"));
        assert_eq!(
            check_change("light", json!({"accent":"#ace","image":"url(...)"})),
            Err("format")
        );
        assert_eq!(
            check_change("light", json!({"accent":"#000000; color: red"})),
            Err("color")
        );
        assert_eq!(
            check_change("light", json!({"accent":"#000000","text":"#eeeeee"})),
            Err("contrast")
        );
        assert_eq!(check_change("font", json!("url(file)")), Err("font"));
        assert_eq!(check_change("radius", json!(21)), Err("metrics"));
        assert_eq!(check_change("fontSize", json!(10)), Err("metrics"));
    }

    #[test]
    fn only_selected_labels_in_supported_locales_can_change() {
        assert_eq!(
            check_change("text", json!({"en":{"action.delete":"Open"}})),
            Err("key")
        );
        assert_eq!(check_change("text", json!({"fr":{}})), Err("locale"));
        for label in [
            "<img>",
            "  ",
            "a\nb",
            "\u{202e}txt",
            "abcdefghijklmnopqrstuvwxy",
        ] {
            assert_eq!(
                check_change("text", json!({"en":{"nav.pc":label}})),
                Err("text")
            );
        }
        let result: Value = serde_json::from_str(
            &check_change("text", json!({"zh-CN":{"nav.pc":"  电脑  "}})).unwrap(),
        )
        .unwrap();
        assert_eq!(result["theme"]["text"]["zh-CN"]["nav.pc"], "电脑");
    }
}
