export type DialogOptions = {
    title: string;
    message: string;
    detail?: string;
    confirmText?: string;
    cancelText?: string;
    tone?: 'neutral' | 'warning' | 'danger';
    signal?: AbortSignal;
    key?: string;
};

export type DialogRequest = Omit<DialogOptions, 'signal'> & {
    id: number;
    notice: boolean;
    returnFocus?: HTMLElement;
};

type Pending = {request: DialogRequest; promise: Promise<boolean>; finish: (value: boolean)=>void; cleanup: ()=>void};
const listeners = new Set<()=>void>();
let pending: Pending[] = [];
let nextId = 0;
const emit = () => {for (const listener of listeners) listener();};
export const getDesktopDialog = () => pending[0]?.request ?? null;
export const subscribeDesktopDialogs = (listener: ()=>void) => {
    listeners.add(listener);
    return () => {listeners.delete(listener);};
};

export function finishDesktopDialog(id: number, accepted: boolean) {
    const item = pending.find(value => value.request.id === id);
    if (!item) return;
    pending = pending.filter(value => value !== item);
    item.cleanup();
    emit();
    item.finish(accepted);
}

export function cancelDesktopDialogs() {
    const previous = pending;
    pending = [];
    for (const item of previous) {item.cleanup();item.finish(false);}
    emit();
}

function requestDialog(options: DialogOptions, notice: boolean): Promise<boolean> {
    if (options.signal?.aborted) return Promise.resolve(false);
    const key = options.key || JSON.stringify([notice,options.title,options.message,options.detail,options.confirmText,options.cancelText,options.tone]);
    const existing = pending.find(item => item.request.key === key);
    if (existing) return existing.promise;
    const {signal,...copy} = options;
    const active = typeof document === 'undefined' ? null : document.activeElement;
    const request: DialogRequest = {...copy,key,notice,id:++nextId,
        returnFocus: typeof HTMLElement !== 'undefined' && active instanceof HTMLElement ? active : undefined};
    let finish!: (value:boolean)=>void;
    const promise = new Promise<boolean>(resolve => {finish=resolve;});
    const abort = () => finishDesktopDialog(request.id,false);
    pending.push({request,promise,finish,cleanup:()=>signal?.removeEventListener('abort',abort)});
    signal?.addEventListener('abort',abort,{once:true});
    emit();
    return promise;
}

export const confirmAction = (options: DialogOptions) => requestDialog(options,false);
export const showNotice = (options: DialogOptions) => requestDialog(options,true).then(()=>undefined);
