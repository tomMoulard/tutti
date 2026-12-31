;; Takes the place of TinyASR in a test. The first sample of a recording is the
;; language: above 0.5 is French, below -0.5 has no words, between 0.25 and 0.5
;; is not clear, and all others are English. Without French in the list,
;; it takes English, because the real one always takes the likeliest of the list. After a change:
;; pnpm dlx --package=wabt wat2wasm e2e/speech/tinyasr.wat -o e2e/speech/tinyasr.wasm
(module
  (memory (export "memory") 256)
  (data (i32.const 16) "[{\"text\":\"Hello\"},{\"text\":\"from\"},{\"text\":\"this\"},{\"text\":\"device.\"}]\00")
  (data (i32.const 128) "[{\"text\":\"Bonjour\"},{\"text\":\"de\"},{\"text\":\"cet\"},{\"text\":\"appareil.\"}]\00")
  (global $free (mut i32) (i32.const 1024))
  (global $words (mut i32) (i32.const 0))

  (func (export "tinyasr_alloc") (param $n i32) (result i32)
    (local $at i32)
    (local.set $at (global.get $free))
    (global.set $free
      (i32.and (i32.add (i32.add (global.get $free) (local.get $n)) (i32.const 15)) (i32.const -16)))
    (local.get $at))
  (func (export "tinyasr_dealloc") (param i32 i32))

  (func (export "tinylid_load") (param i32 i32) (result i32) (i32.const 1))
  (func (export "tinylid_set_vad") (param i32 i32 i32) (result i32) (i32.const 0))
  (func $has_french (param $codes i32) (result i32)
    (loop $next (result i32)
      (if (i32.eqz (i32.load8_u (local.get $codes))) (then (return (i32.const 0))))
      (if (i32.eq (i32.load16_u (local.get $codes)) (i32.const 0x7266)) (then (return (i32.const 1))))
      (local.set $codes (i32.add (local.get $codes) (i32.const 1)))
      (br $next)))
  (func (export "tinylid_detect")
    (param $m i32) (param $audio i32) (param $n i32) (param $codes i32)
    (param $out i32) (param $size i32) (param $sure i32) (result i32)
    (local $first f32)
    (local.set $first (f32.load (local.get $audio)))
    (if (f32.lt (local.get $first) (f32.const -0.5)) (then (return (i32.const 0))))
    (f32.store (local.get $sure) (f32.const 0.9))
    (i32.store (local.get $out) (i32.const 0x6e65)) ;; "en"
    (if (f32.gt (local.get $first) (f32.const 0.25))
      (then ;; the first of the codes, which has two letters
        (f32.store (local.get $sure) (f32.const 0.3))
        (i32.store (local.get $out) (i32.load16_u (local.get $codes)))))
    (if (f32.gt (local.get $first) (f32.const 0.5))
      (then
        (f32.store (local.get $sure) (f32.const 0.9))
        (if (call $has_french (local.get $codes))
          (then (i32.store (local.get $out) (i32.const 0x7266)))))) ;; "fr"
    (i32.const 1))

  (func (export "tinyasr_load") (param i32 i32 i32 i32 i32 i32) (result i32) (i32.const 1))
  (func (export "tinyasr_free") (param i32))
  (func (export "tinyasr_file_new") (param $m i32) (param $code i32) (param i32 i32 i32) (result i32)
    (global.set $words
      (select (i32.const 128) (i32.const 16)
        (i32.eq (i32.load16_u (local.get $code)) (i32.const 0x7266))))
    (i32.const 1))
  (func (export "tinyasr_file_push") (param i32 i32 i32))
  (func (export "tinyasr_file_finish") (param i32))
  (func (export "tinyasr_file_next") (param i32) (result i32)
    (local $words i32)
    (local.set $words (global.get $words))
    (global.set $words (i32.const 0))
    (local.get $words))
  (func (export "tinyasr_file_free") (param i32)))
