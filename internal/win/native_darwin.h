// What Go asks of AppKit. Texts are UTF-8.

// words: Hide, Quit, Edit, Undo, Redo, Cut, Copy, Paste, Select all, Window, Minimize, Close
int rcShow(const char *url, const char **words); // on the main thread, until the window is closed or rcClose
void rcError(const char *text);                   // on the main thread, until the user closes it
void rcClose(void);                              // from any thread
int rcDrag(const char *file);                    // from any other thread, until the button is released

typedef struct { int x, y, w, h; } RCPlace; // from the top left of the first screen
RCPlace rcScreen(RCPlace want);             // the usable part of the screen that holds want, or of the main one
int rcMini(int on, RCPlace p);              // both from any thread but the main one, while the window is shown

char *rcLanguage(void);                          // to free
