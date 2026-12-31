import type {ModuleDef} from '../../game-modules';
import type {RecentSave} from '../../hooks/useRecentSaves';

export function recentCountForModule(module: ModuleDef, recent: RecentSave[]): number {
    if (recent.length === 0) return 0;
    return recent.filter((entry) => entry.gameId === module.id).length;
}
