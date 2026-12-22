import {createContext,useContext,useEffect,useState,useRef,useCallback,type ReactNode} from 'react';
import {useLocation,useNavigate} from 'react-router';
import {request,invalidatePrivateRequests,type Session} from './api';
import {errorText} from './errors';
const signedOut:Session={kind:'signed_out',active_exam_id:null,last_ended_exam_id:null};
const Context=createContext<{session?:Session;error:string;update:(session:Session|undefined)=>void;refresh:()=>void}>({error:'',update:()=>{},refresh:()=>{}});
export function clearPrivateHints(){try{for(const key of Object.keys(sessionStorage))if(key.startsWith('pdr:exam:'))sessionStorage.removeItem(key);}catch{/* Storage is optional. */}}
export function SessionProvider({children}:{children:ReactNode}){
  const [session,setSession]=useState<Session>();const [error,setError]=useState('');const [version,setVersion]=useState(0);const revision=useRef(0);
  const update=useCallback((value:Session|undefined)=>{revision.current++;invalidatePrivateRequests();setSession(value);setError('');},[]);
  const {pathname}=useLocation();const navigate=useNavigate();
  useEffect(()=>{
    let alive=true;const requestRevision=++revision.current;
    request<Session>('/session').then(s=>{if(alive&&requestRevision===revision.current){setSession(s);setError('');}}).catch(e=>{if(alive&&requestRevision===revision.current)setError(errorText(e));});
    return()=>{alive=false;};
  },[pathname,version]);
  useEffect(()=>{const expired=()=>{clearPrivateHints();update(signedOut);navigate('/sign-in',{replace:true});};window.addEventListener('pdr-session-expired',expired);return()=>window.removeEventListener('pdr-session-expired',expired);},[navigate,update]);
  return <Context.Provider value={{session,error,update,refresh:()=>setVersion(v=>v+1)}}>{children}</Context.Provider>;
}
export const useSession=()=>useContext(Context);
