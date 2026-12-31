const cancelledCalls = new WeakSet<object>();

export function cancelNativeCall(call: {cancel(): unknown}) {
    cancelledCalls.add(call);
    void call.cancel();
}

// Wails reports a Go method's late rejection separately after its promise was
// cancelled. Only the expected acknowledgement from a call we cancelled is benign.
export function isExpectedNativeCancellation(reason: unknown): boolean {
    if (!(reason instanceof Error) || reason.name !== 'CancelledRejectionError') return false;
    const {promise, cause} = reason as Error & {promise?: object; cause?: unknown};
    return !!promise && cancelledCalls.has(promise) && cause instanceof Error &&
        cause.name === 'RuntimeError' && cause.message === 'context canceled';
}
