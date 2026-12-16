// gv.h — C surface of the macOS viewer (implemented in gv_darwin.m).
#ifndef GOPRO9_GV_H
#define GOPRO9_GV_H

#include <stddef.h>
#include <stdint.h>

// gv_init creates the application, window and display layer. Main thread only.
int gv_init(const char *title, int rotate);

// gv_set_format installs SPS/PPS and reports the coded size. Any thread.
int gv_set_format(const uint8_t *sps, size_t sps_len, const uint8_t *pps, size_t pps_len, int *width, int *height);

// gv_enqueue submits one AVCC access unit. Returns 0 on success, 1 when the
// layer had failed and was flushed (caller should resume at a keyframe), or a
// negative OSStatus. Any thread.
int gv_enqueue(const uint8_t *data, size_t len);

// gv_run runs the Cocoa event loop until the window closes. Main thread only.
void gv_run(void);

// gv_set_rotation turns the picture to 0, 90, 180 or 270 degrees clockwise
// and reshapes the window. Any thread.
void gv_set_rotation(int degrees);

// gv_rotation returns the current rotation in degrees.
int gv_rotation(void);

// gv_set_title changes the window title. Any thread.
void gv_set_title(const char *title);

// gv_close closes the window from any thread, which makes gv_run return.
void gv_close(void);

#endif
