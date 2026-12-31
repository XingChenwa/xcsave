package xcengine

import "strings"

// playerFaces maps each player character to its local avatar asset (the
// bundled portrait under frontend/public/faces/<name>.webp). These are the
// game's two protagonists; the frontend resolves them by character name, so no
// hash is needed here.
var playerFaces = map[string]bool{
	"Lucia": true,
	"Jason": true,
}

// npcNameZh maps the game's NPC look display names (as exported in
// legacy-src/lib/src/data/npc_looks_data.dart) to their Chinese transliteration,
// so the wardrobe / player-model / NPC-swap rows read "曼迪" instead of "Mandy".
// Names not listed here fall back to the original English text.
var npcNameZh = map[string]string{
	// lucia (fr1) looks
	"mandy":     "曼迪",
	"vicki":     "维琪",
	"andrea":    "安德莉亚",
	"andy":      "安迪",
	"annabelle": "安娜贝尔",
	"bailey":    "贝莉",
	"briana":    "布丽安娜",
	"celine":    "塞琳",
	"jaylah":    "杰拉",
	"sexyy red": "赛克西·雷德",
	"valentina": "瓦伦蒂娜",
	// jason (mr1) looks
	"andrés":       "安德烈斯",
	"billy":        "比利",
	"bledar":       "布莱达",
	"bush":         "布什",
	"cal":          "卡尔",
	"castro":       "卡斯特罗",
	"chester":      "切斯特",
	"césar":        "塞萨尔",
	"danny":        "丹尼",
	"dj tipdollaz": "DJ 蒂普多拉兹",
	"donnie":       "唐尼",
	"dook":         "杜克",
	"doug":         "道格",
	"dre'quan":     "德雷昆",
	"dwnply":       "DWNPLY",
	"elonzo":       "埃隆佐",
	"erjon":        "埃尔琼",
	"gustavo":      "古斯塔沃",
	"halifax":      "哈利法克斯",
	"older jason":  "老杰森",
}

// npcNameLabel returns the display label for an NPC look name: the Chinese
// transliteration when known, otherwise the original name. It returns a
// {"zh": ..., "en": ...} shape when a translation exists so the frontend's
// generic L10n handling shows the Chinese text (with the English as fallback).
func npcNameLabel(english string) any {
	key := strings.ToLower(strings.TrimSpace(english))
	if zh, ok := npcNameZh[key]; ok && zh != english {
		return map[string]any{"zh": zh, "en": english}
	}
	return english
}
