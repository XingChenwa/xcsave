"""Package the independent SwiftUI app and native protocol/editor sources for Mac."""
import argparse
import importlib.util
from pathlib import Path

if __name__ == '__main__':
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--output',type=Path)
    args=parser.parse_args()
    script=Path(__file__).with_name('build-native-mobile.py')
    spec=importlib.util.spec_from_file_location('native_mobile_builder',script)
    builder=importlib.util.module_from_spec(spec)
    spec.loader.exec_module(builder)
    builder.package_ios(args.output)
