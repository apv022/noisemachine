/* Every symbol of the vendored RNNoise gets a prefix, so it can live beside
   other libraries that carry the same CELT and KISS FFT code. */
#define common nmrn_common
#define compute_rnn nmrn_compute_rnn
#define rnn_autocorr nmrn_rnn_autocorr
#define rnn_fft_alloc nmrn_rnn_fft_alloc
#define rnn_fft_alloc_arch_c nmrn_rnn_fft_alloc_arch_c
#define rnn_fft_alloc_twiddles nmrn_rnn_fft_alloc_twiddles
#define rnn_fft_c nmrn_rnn_fft_c
#define rnn_fft_free nmrn_rnn_fft_free
#define rnn_fft_free_arch_c nmrn_rnn_fft_free_arch_c
#define rnn_fft_impl nmrn_rnn_fft_impl
#define rnn_ifft_c nmrn_rnn_ifft_c
#define rnn_lpc nmrn_rnn_lpc
#define rnn_pitch_downsample nmrn_rnn_pitch_downsample
#define rnn_pitch_search nmrn_rnn_pitch_search
#define rnn_pitch_xcorr nmrn_rnn_pitch_xcorr
#define rnn_remove_doubling nmrn_rnn_remove_doubling
#define rnnoise_create nmrn_rnnoise_create
#define rnnoise_destroy nmrn_rnnoise_destroy
#define rnnoise_get_frame_size nmrn_rnnoise_get_frame_size
#define rnnoise_get_size nmrn_rnnoise_get_size
#define rnnoise_init nmrn_rnnoise_init
#define rnnoise_model_orig nmrn_rnnoise_model_orig
#define rnnoise_process_frame nmrn_rnnoise_process_frame
