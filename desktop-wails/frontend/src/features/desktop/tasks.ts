import {cleanError, isCancelled} from '../../lib/format';
export class TaskCancelled extends Error {constructor(){super('canceled');this.name='AbortError';}}
const activeTasks=new Set<string>();
// IDs are only used to reconcile local progress rows. WKWebView may
// withhold randomUUID on custom protocols.
let sequence = 0;
export const localTaskId = () => crypto.randomUUID?.() ?? 'task-' + Date.now() + '-' + ++sequence;
export const hasActiveTasks=()=>activeTasks.size>0;
export type Job = {
    id: string;
    name: string;
    status: 'busy' | 'done' | 'error' | 'cancel';
    time: number;
    message?: string;
    progress?: number;
    source?: 'module' | 'app' | 'ps5' | 'upload';
    moduleId?: string;
    version?: string;
    channel?: string;
};
export async function trackTask<T>(name: string, run: () => Promise<T>): Promise<T> {
    const id = localTaskId();
    activeTasks.add(id);
    const emit = (status: Job['status'], message?: string) =>
        window.dispatchEvent(
            new CustomEvent<Job>('xc:task', {detail: {id, name, status, time: Date.now(), message}}),
        );
    emit('busy');
    try {
        const value = await run();
        emit('done');
        return value;
    } catch (e) {
        emit(e instanceof TaskCancelled || isCancelled(cleanError(e)) ? 'cancel' : 'error', cleanError(e));
        throw e;
    } finally {
        activeTasks.delete(id);
    }
}
