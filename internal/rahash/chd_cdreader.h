#ifndef ARMCADE_CHD_CDREADER_H
#define ARMCADE_CHD_CDREADER_H

#include "rc_hash.h"

/* rcheevos' cdreader with CHD support: a CHD opens through libchdr and answers sector reads from its decompressed
 * hunks, a CD image through its track metadata, a DVD image (no tracks, 2048-byte sectors) as one data track;
 * anything else (an .iso, a .cue) is handed to rcheevos' own reader. Ported from Blip, written against the CHD track
 * metadata as MAME defines it. */
void armcade_chd_cdreader(rc_hash_cdreader_t* reader);

#endif
