/* Build with wasi-sdk clang -O2 -Wl,--strip-all. This guest retains a counter. */
#include <stdio.h>
#include <stdint.h>
#include <string.h>
#include <time.h>
int main(void) {
    unsigned int counter=0;
    for (;;) {
        unsigned char header[4];
        if(fread(header,1,4,stdin)!=4)return 0;
        uint32_t size=(uint32_t)header[0]|((uint32_t)header[1]<<8)|((uint32_t)header[2]<<16)|((uint32_t)header[3]<<24);
        if(size==0||size>4096)return 1;
        char input[4097];if(fread(input,1,size,stdin)!=size)return 1;input[size]=0;
        if(strstr(input,"exit-two")){fputs("can't open file /module/private-file?token=secret",stderr);return 2;}
        if(strstr(input,"verbose")){for(int i=0;i<80000;i++)fputc('x',stderr);fflush(stderr);}
        if(strstr(input,"hang")){struct timespec wait={0,10000000};for(;;)nanosleep(&wait,0);}
        char output[128];int length=snprintf(output,sizeof(output),"{\"status\":200,\"body\":{\"counter\":%u}}",++counter);
        header[0]=length;header[1]=length>>8;header[2]=length>>16;header[3]=length>>24;
        fwrite(header,1,4,stdout);fwrite(output,1,length,stdout);fflush(stdout);
        if(strstr(input,"idle-spin")){struct timespec wait={0,10000000};for(;;)nanosleep(&wait,0);}
    }
}
