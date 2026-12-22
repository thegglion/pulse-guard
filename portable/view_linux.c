//go:build linux && cgo

#include <gtk/gtk.h>
#include <dlfcn.h>
#include <string.h>
extern int pulseCommand(void);

static GtkWidget *panel, *widget;
static const char *miniURL;
static GtkWidget *(*newView)(void);
static void (*loadURL)(GtkWidget*,const char*);
static void *(*requestForDecision)(void*);
static const char *(*requestURI)(void*);
static void (*deny)(void*);
static gboolean policy(GtkWidget *view,void *decision,int type,gpointer url){
    if(type==2)return FALSE; // response
    if(type==0){
        const char *uri=requestURI(requestForDecision(decision));
        if(uri && strncmp(uri,url,strcspn(url,"#?"))==0)return FALSE;
    }
    deny(decision);
    return TRUE;
}
static GtkWidget *createPanel(const char *url,gboolean mini){
    GtkWidget *w=gtk_window_new(GTK_WINDOW_TOPLEVEL);
    gtk_window_set_title(GTK_WINDOW(w),mini?"Pulse · Виджет":"Pulse");
    gtk_window_set_default_size(GTK_WINDOW(w),mini?270:1120,mini?170:780);
    gtk_window_set_keep_above(GTK_WINDOW(w),mini);
    gtk_window_set_position(GTK_WINDOW(w),GTK_WIN_POS_CENTER);
    g_signal_connect(w,"delete-event",G_CALLBACK(gtk_widget_hide_on_delete),NULL);
    GtkWidget *view=newView();
    g_signal_connect(view,"decide-policy",G_CALLBACK(policy),(gpointer)url);
    gtk_container_add(GTK_CONTAINER(w),view);
    loadURL(view,url);
    gtk_widget_show_all(w);
    return w;
}
static gboolean tick(gpointer data){
    switch(pulseCommand()){
        case -1:gtk_main_quit();return G_SOURCE_REMOVE;
        case 1:gtk_window_present(GTK_WINDOW(panel));break;
        case 2:
            if(!widget)widget=createPanel(miniURL,TRUE);
            gtk_window_present(GTK_WINDOW(widget));break;
    }
    return G_SOURCE_CONTINUE;
}
int pulseRun(const char *url,const char *mini){
    g_set_prgname("pulse");
    g_set_application_name("Pulse");
    if(!gtk_init_check(NULL,NULL))return 1;
    g_object_set(gtk_settings_get_default(),"gtk-application-prefer-dark-theme",TRUE,NULL);
    void *lib=dlopen("libwebkit2gtk-4.1.so.0",RTLD_NOW|RTLD_LOCAL);
    if(lib){
        newView=dlsym(lib,"webkit_web_view_new");
        loadURL=dlsym(lib,"webkit_web_view_load_uri");
        requestForDecision=dlsym(lib,"webkit_navigation_policy_decision_get_request");
        requestURI=dlsym(lib,"webkit_uri_request_get_uri");
        deny=dlsym(lib,"webkit_policy_decision_ignore");
    }
    if(!newView||!loadURL||!requestForDecision||!requestURI||!deny){
        GtkWidget *dialog=gtk_message_dialog_new(NULL,GTK_DIALOG_MODAL,GTK_MESSAGE_ERROR,GTK_BUTTONS_CLOSE,
            "Pulse требует WebKitGTK 4.1. Установи пакет WebKitGTK 4.1 из репозитория системы и снова открой Pulse. Для Ubuntu и Debian нужен libwebkit2gtk-4.1-0.");
        gtk_dialog_run(GTK_DIALOG(dialog));
        gtk_widget_destroy(dialog);
        return 1;
    }
    miniURL=mini;
    panel=createPanel(url,FALSE);
    g_timeout_add(250,tick,NULL);
    gtk_main();
    return 0;
}
