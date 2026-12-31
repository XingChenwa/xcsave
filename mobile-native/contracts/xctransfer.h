#ifndef XCSAVE_EXISTING_XCTRANSFER_H
#define XCSAVE_EXISTING_XCTRANSFER_H

/* Interface inventory derived from the existing Rust lib.rs, not an engine
 * implementation. All buffers remain owned by that original library until
 * released with the matching function below. */
#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

/* Static library-owned string: NEVER pass this pointer to xc_string_free. */
const char *xc_version(void);

/* Synchronous worker-thread call. Input is the existing binary wire payload,
 * with no sidecar framing. Success: response != NULL, length set, error NULL.
 * Failure: response NULL, error is code + newline + message. */
uint8_t *xc_execute(const uint8_t *request, size_t request_len,
                    size_t *out_len, char **error);
void xc_buffer_free(uint8_t *response, size_t exact_out_len);
void xc_string_free(char *error);

/* Control-thread calls must remain available while workers block on sockets. */
void xc_dispose(void);
void xc_configure_timeout(uint64_t timeout_ms);

#ifdef __cplusplus
}
#endif
#endif
