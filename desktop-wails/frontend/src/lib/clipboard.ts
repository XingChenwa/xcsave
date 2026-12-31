import {Clipboard, System} from '@wailsio/runtime';

// WKWebView does not always expose navigator.clipboard for a bundled app
// origin. Use the native pasteboard only inside the macOS desktop host.
export async function copyText(text: string) {
    if (System.IsMac()) return Clipboard.SetText(text);
    await navigator.clipboard.writeText(text);
}
