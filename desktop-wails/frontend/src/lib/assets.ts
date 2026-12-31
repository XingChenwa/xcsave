import type {RowDef} from '../types';

// Local bundled assets: protagonist avatars and NPC face thumbnails live under
// frontend/public/faces, vehicle art under frontend/public/vehicles. Vite serves
// /public at the site root and the Wails asset server exposes the built dist
// verbatim, so these absolute paths resolve in both preview and the packaged app.
export const faceUrl = (hash: string): string => `/faces/npc/${hash}.webp`;
export const playerFaceUrl = (character: string): string => `/faces/${character.toLowerCase()}.webp`;
export const vehicleArtUrl = (filename: string): string => `/vehicles/${filename}`;

/**
 * Resolves a Dart-side _visualItem to a bundled image URL. The image field is a
 * path like "assets/editor_art/vehicles/banshee-320.webp"; keep just the file
 * name and serve it from the /vehicles bundle.
 */
export function resolveVisualArt(visual: RowDef['visual']): string | null {
    const raw = visual?.image;
    if (typeof raw !== 'string' || !raw) return null;
    const leaf = raw.split('/').pop() || '';
    return leaf ? vehicleArtUrl(leaf) : null;
}
