#ifndef NM_MP3DEC_H
#define NM_MP3DEC_H
#include <stddef.h>
typedef struct nm_mp3 nm_mp3;
nm_mp3 *nm_mp3_open(const void *data, size_t size);
int nm_mp3_channels(const nm_mp3 *d);
int nm_mp3_rate(const nm_mp3 *d);
size_t nm_mp3_read(nm_mp3 *d, size_t frames, float *out);
void nm_mp3_close(nm_mp3 *d);
#endif
