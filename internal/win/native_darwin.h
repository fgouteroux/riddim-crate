// What Go asks of AppKit. Texts are UTF-8.

// words: Hide, Quit, Edit, Undo, Redo, Cut, Copy, Paste, Select all, Window, Minimize, Close
int rcShow(const char *url, const char **words); // on the main thread, until the window is closed or rcClose
void rcClose(void);                              // from any thread
int rcDrag(const char *file);                    // from any other thread, until the button is released
char *rcLanguage(void);                          // to free
