#[cfg(any(target_arch = "wasm32", test))]
mod theme;

/// Rust owns the shared buffer. No allocator pointers or host functions cross
/// the Wasm boundary. JS writes UTF-8 at buffer(), calls compile_theme(length),
/// then reads that many result bytes at buffer() in the new memory view.
#[cfg(target_arch = "wasm32")]
mod wasm {
    use crate::theme;
    use std::cell::RefCell;

    thread_local! {
        static BUFFER: RefCell<Vec<u8>> = RefCell::new(vec![0; theme::MAX_BYTES]);
    }

    #[no_mangle]
    pub extern "C" fn buffer() -> *mut u8 {
        BUFFER.with_borrow_mut(|b| b.as_mut_ptr())
    }

    #[no_mangle]
    pub extern "C" fn compile_theme(len: usize) -> usize {
        BUFFER.with_borrow_mut(|b| {
            let result = if len > theme::MAX_BYTES {
                Err("size")
            } else {
                theme::compile(&b[..len])
            };
            let output = match result {
                Ok(value) => value,
                Err(code) => serde_json::json!({ "error": code }).to_string(),
            };
            let n = output.len();
            b.resize(theme::MAX_BYTES.max(n), 0);
            b[..n].copy_from_slice(output.as_bytes());
            n
        })
    }
}
