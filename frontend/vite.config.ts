import {defineConfig} from 'vite';
import vue from '@vitejs/plugin-vue';
export default defineConfig({plugins:[vue()],build:{target:['es2020','safari16']},server:{host:'127.0.0.1',port:9250,strictPort:true}});
