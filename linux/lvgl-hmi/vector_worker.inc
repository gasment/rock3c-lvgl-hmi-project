#include <spawn.h>
#include <errno.h>
#include <sys/wait.h>
extern char **environ;

// Keep SVG parsers in the existing resource helper, outside the LVGL process.
static unsigned char *render_vector(int fd,image_key_t k){
    const char *helper=getenv("HMI_RESOURCE_IMPORT");
    if(!helper||!*helper)helper="/opt/rock3c-lvgl-hmi/bin/hmi-resource-import";
    char args[64];
    snprintf(args,sizeof args,"%d,%d,%d,%d",k.w,k.h,k.fit,k.pos);
    char *argv[]={(char*)helper,"svg-render",args,NULL};
    int output[2];
    unsigned char *data=NULL;
    if(pipe2(output,O_CLOEXEC))goto end;
    posix_spawn_file_actions_t actions;
    pid_t pid;
    if(posix_spawn_file_actions_init(&actions))goto pipes;
    int fail=posix_spawn_file_actions_adddup2(&actions,fd,STDIN_FILENO)||
        posix_spawn_file_actions_adddup2(&actions,output[1],STDOUT_FILENO)||
        posix_spawn_file_actions_addclosefrom_np(&actions,3)||
        posix_spawn(&pid,helper,&actions,NULL,argv,environ);
    posix_spawn_file_actions_destroy(&actions);
    if(fail)goto pipes;
    close(output[1]);output[1]=-1;
    size_t size=cost(k),used=0;
    data=malloc(size);
    while(data&&used<size){
        ssize_t n=read(output[0],data+used,size-used);
        if(n<0&&errno==EINTR)continue;
        if(n<=0)break;
        used+=n;
    }
    close(output[0]);output[0]=-1;
    int status;
    pid_t child;
    do {child=waitpid(pid,&status,0);}while(child<0&&errno==EINTR);
    if(child!=pid||!WIFEXITED(status)||WEXITSTATUS(status)||used!=size){
        free(data);data=NULL;
    }
pipes:
    if(output[0]>=0)close(output[0]);
    if(output[1]>=0)close(output[1]);
end:
    close(fd);
    return data;
}
